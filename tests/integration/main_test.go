package integration

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func newIntegrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL belum diatur; integration test dilewati")
	}

	ctx := t.Context()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("gagal membuat koneksi database test: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("gagal terhubung ke database test: %v", err)
	}

	var schemaReady bool
	err = pool.QueryRow(ctx, `
		SELECT
			to_regclass('categories') IS NOT NULL
			AND to_regclass('products') IS NOT NULL
			AND to_regclass('daily_production_loads') IS NOT NULL
			AND to_regclass('orders') IS NOT NULL
			AND to_regclass('order_items') IS NOT NULL
	`).Scan(&schemaReady)

	if err != nil || !schemaReady {
		pool.Close()
		t.Fatalf(
			"schema database belum lengkap; jalankan migration terlebih dahulu: %v",
			err,
		)
	}

	t.Cleanup(func() {
		pool.Close()
	})

	return pool
}
