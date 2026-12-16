package repository

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrNotFound menandakan data tidak ditemukan.
	ErrNotFound = errors.New("data tidak ditemukan")

	// ErrDuplicate menandakan data sudah tersedia atau duplikat.
	ErrDuplicate = errors.New("data duplikat")

	// ErrInvalidID menandakan ID tidak valid.
	ErrInvalidID = errors.New("ID tidak valid")

	// ErrConflict menandakan data mengalami konflik perubahan.
	ErrConflict = errors.New("data mengalami konflik perubahan")
)

// pgErrorCode mengambil kode error PostgreSQL dari sebuah error.
func pgErrorCode(err error) string {
	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) {
		return pgErr.Code
	}

	return ""
}
