package postgres

import (
	"context"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

func (s *Store) CreateUser(ctx context.Context, email, passwordHash, statusSlug string) (domain.User, error) {
	const query = `
INSERT INTO users (email, password_hash, status_slug)
VALUES ($1, $2, $3)
RETURNING id, email, password_hash, status_slug, created_at`

	var u domain.User
	err := s.pool.QueryRow(ctx, query, email, passwordHash, statusSlug).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.StatusSlug, &u.CreatedAt,
	)
	if err != nil {
		return domain.User{}, mapError(err)
	}
	return u, nil
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	const query = `
SELECT id, email, password_hash, status_slug, created_at
FROM users
WHERE email = $1`

	var u domain.User
	err := s.pool.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.StatusSlug, &u.CreatedAt,
	)
	if err != nil {
		return domain.User{}, mapError(err)
	}
	return u, nil
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (domain.User, error) {
	const query = `
SELECT id, email, password_hash, status_slug, created_at
FROM users
WHERE id = $1`

	var u domain.User
	err := s.pool.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.StatusSlug, &u.CreatedAt,
	)
	if err != nil {
		return domain.User{}, mapError(err)
	}
	return u, nil
}

func (s *Store) GetUserByStatusSlug(ctx context.Context, slug string) (domain.User, error) {
	const query = `
SELECT id, email, password_hash, status_slug, created_at
FROM users
WHERE status_slug = $1`

	var u domain.User
	err := s.pool.QueryRow(ctx, query, slug).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.StatusSlug, &u.CreatedAt,
	)
	if err != nil {
		return domain.User{}, mapError(err)
	}
	return u, nil
}
