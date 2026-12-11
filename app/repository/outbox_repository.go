package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"bakeorder/app/model"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SQLExecutor dipenuhi oleh *pgxpool.Pool, pgx.Tx, maupun interface DBTX.
type SQLExecutor interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

type OutboxRepository interface {
	Insert(ctx context.Context, eventType string, event any) error
	InsertWithExec(ctx context.Context, exec SQLExecutor, eventType string, event any) error
	RunBatchTx(ctx context.Context, limit int, fn func(events []model.OutboxEvent) ([]int64, error)) error
}

type outboxPostgresRepository struct {
	pool *pgxpool.Pool
}

func NewOutboxRepository(pool *pgxpool.Pool) OutboxRepository {
	return &outboxPostgresRepository{pool: pool}
}

func (r *outboxPostgresRepository) Insert(ctx context.Context, eventType string, event any) error {
	return r.InsertWithExec(ctx, r.pool, eventType, event)
}

func (r *outboxPostgresRepository) InsertWithExec(ctx context.Context, exec SQLExecutor, eventType string, event any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal payload outbox: %w", err)
	}
	if _, err := exec.Exec(ctx,
		`INSERT INTO outbox (event_type, payload) VALUES ($1, $2)`,
		eventType, payload,
	); err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}
	return nil
}

// RunBatchTx membuka 1 transaksi non-retry, mengunci event pending dengan SKIP LOCKED,
// lalu menandai event yang berhasil dipublish oleh fn.
func (r *outboxPostgresRepository) RunBatchTx(
	ctx context.Context,
	limit int,
	fn func(events []model.OutboxEvent) ([]int64, error),
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin outbox batch tx: %w", err)
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()

	rows, err := tx.Query(ctx, `
		SELECT id, event_type, payload, created_at
		FROM outbox
		WHERE published_at IS NULL
		ORDER BY id
		LIMIT $1
		FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return fmt.Errorf("fetch unpublished outbox: %w", err)
	}

	events := make([]model.OutboxEvent, 0)
	for rows.Next() {
		var e model.OutboxEvent
		if err := rows.Scan(&e.ID, &e.EventType, &e.Payload, &e.CreatedAt); err != nil {
			rows.Close()
			return fmt.Errorf("scan outbox event: %w", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate outbox events: %w", err)
	}
	rows.Close()

	if len(events) == 0 {
		return tx.Commit(ctx)
	}

	publishedIDs, err := fn(events)
	if len(publishedIDs) > 0 {
		if _, markErr := tx.Exec(ctx, `
			UPDATE outbox
			SET published_at = NOW()
			WHERE id = ANY($1)`, publishedIDs,
		); markErr != nil {
			return fmt.Errorf("mark outbox published: %w", markErr)
		}
	}
	if err != nil {
		// Commit batch yang sudah sempat masuk antrean sebelum kegagalan agar tidak dikirim ganda.
		if len(publishedIDs) > 0 {
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return fmt.Errorf("commit partial outbox: %w", commitErr)
			}
		}
		return err
	}

	return tx.Commit(ctx)
}
