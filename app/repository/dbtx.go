package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, arguments ...any) pgx.Row
}

type TxManager interface {
	WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error
	WithTxOnce(ctx context.Context, fn func(tx pgx.Tx) error) error
}

type PostgresTxManager struct {
	pool *pgxpool.Pool
}

func NewTxManager(pool *pgxpool.Pool) *PostgresTxManager {
	return &PostgresTxManager{pool: pool}
}

// WithTx retries up to 3 attempts for serialization failures
// and deadlocks only.
func (m *PostgresTxManager) WithTx(
	ctx context.Context,
	fn func(tx pgx.Tx) error,
) error {
	const maxAttempts = 3

	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err := m.runTransaction(ctx, fn)
		if err == nil {
			return nil
		}

		lastErr = err

		if !isRetryableTransactionError(err) || attempt == maxAttempts {
			return err
		}

		// Short backoff before retrying.
		delay := time.Duration(attempt) * 100 * time.Millisecond
		timer := time.NewTimer(delay)

		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	return lastErr
}

// WithTxOnce runs a transaction exactly once without retry.
func (m *PostgresTxManager) WithTxOnce(
	ctx context.Context,
	fn func(tx pgx.Tx) error,
) error {
	return m.runTransaction(ctx, fn)
}

func (m *PostgresTxManager) runTransaction(
	ctx context.Context,
	fn func(tx pgx.Tx) error,
) error {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() {
		rollbackCtx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func isRetryableTransactionError(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}

	return pgErr.Code == "40001" || pgErr.Code == "40P01"
}
