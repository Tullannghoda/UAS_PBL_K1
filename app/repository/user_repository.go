package repository

import (
	"context"
	"errors"
	"fmt"

	"bakeorder/app/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUserNotFound  = errors.New("pengguna tidak ditemukan")
	ErrUserDuplicate = errors.New("username atau email sudah terdaftar")
)

type UserRepository interface {
	Create(ctx context.Context, user model.User) (model.User, error)
	FindByUsername(ctx context.Context, username string) (model.User, error)
	FindByID(ctx context.Context, id int64) (model.User, error)
}

type userPostgresRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) UserRepository {
	return &userPostgresRepository{pool: pool}
}

func (r *userPostgresRepository) Create(ctx context.Context, user model.User) (model.User, error) {
	var created model.User
	err := r.pool.QueryRow(ctx, `
		INSERT INTO users (name, username, email, password_hash, phone, role, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, name, username, email, password_hash, phone, role, is_active, created_at`,
		user.Name,
		user.Username,
		user.Email,
		user.PasswordHash,
		user.Phone,
		user.Role,
		user.IsActive,
	).Scan(
		&created.ID,
		&created.Name,
		&created.Username,
		&created.Email,
		&created.PasswordHash,
		&created.Phone,
		&created.Role,
		&created.IsActive,
		&created.CreatedAt,
	)
	if err != nil {
		if isUniquePGError(err) {
			return model.User{}, ErrUserDuplicate
		}
		return model.User{}, fmt.Errorf("create user: %w", err)
	}
	return created, nil
}

func (r *userPostgresRepository) FindByUsername(ctx context.Context, username string) (model.User, error) {
	return r.findOne(ctx, `
		SELECT id, name, username, email, password_hash, phone, role, is_active, created_at
		FROM users
		WHERE LOWER(username) = LOWER($1)`, username)
}

func (r *userPostgresRepository) FindByID(ctx context.Context, id int64) (model.User, error) {
	return r.findOne(ctx, `
		SELECT id, name, username, email, password_hash, phone, role, is_active, created_at
		FROM users
		WHERE id = $1`, id)
}

func (r *userPostgresRepository) findOne(ctx context.Context, query string, arg any) (model.User, error) {
	var u model.User
	err := r.pool.QueryRow(ctx, query, arg).Scan(
		&u.ID,
		&u.Name,
		&u.Username,
		&u.Email,
		&u.PasswordHash,
		&u.Phone,
		&u.Role,
		&u.IsActive,
		&u.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, ErrUserNotFound
	}
	if err != nil {
		return model.User{}, fmt.Errorf("find user: %w", err)
	}
	return u, nil
}

func isUniquePGError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
