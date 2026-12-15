package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bakeorder/app/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type NotificationRepository interface {
	ClaimAndRun(ctx context.Context, n model.Notification, sendFn func() error) (alreadySent bool, err error)
	FindByUser(ctx context.Context, userID int64, limit int) ([]model.Notification, error)
}

type notificationPostgresRepository struct {
	pool *pgxpool.Pool
}

func NewNotificationRepository(pool *pgxpool.Pool) NotificationRepository {
	return &notificationPostgresRepository{pool: pool}
}

// ClaimAndRun memastikan idempotency dengan UNIQUE(outbox_id) dan ON CONFLICT DO NOTHING
// dalam 1 transaksi tanpa retry otomatis (pola WithTxOnce).
func (r *notificationPostgresRepository) ClaimAndRun(
	ctx context.Context,
	n model.Notification,
	sendFn func() error,
) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin notification claim tx: %w", err)
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()

	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO notifications (outbox_id, user_id, channel, subject, body)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (outbox_id) DO NOTHING
		RETURNING id`,
		n.OutboxID, n.UserID, n.Channel, n.Subject, n.Body,
	).Scan(&id)

	if errors.Is(err, pgx.ErrNoRows) {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return false, commitErr
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim notification: %w", err)
	}

	if sendFn != nil {
		if err := sendFn(); err != nil {
			return false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit notification tx: %w", err)
	}
	return false, nil
}

func (r *notificationPostgresRepository) FindByUser(ctx context.Context, userID int64, limit int) ([]model.Notification, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, outbox_id, user_id, channel, subject, body, sent_at
		FROM notifications
		WHERE user_id = $1
		ORDER BY outbox_id DESC
		LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("find notifications by user: %w", err)
	}
	defer rows.Close()

	result := make([]model.Notification, 0)
	for rows.Next() {
		var n model.Notification
		if err := rows.Scan(&n.ID, &n.OutboxID, &n.UserID, &n.Channel, &n.Subject, &n.Body, &n.SentAt); err != nil {
			return nil, fmt.Errorf("scan notification: %w", err)
		}
		result = append(result, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notifications: %w", err)
	}
	return result, nil
}
