package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
)

type SessionRepository interface {
	Create(ctx context.Context, session domain.AdminSession) error
	GetByID(ctx context.Context, id string) (domain.AdminSession, error)
	Delete(ctx context.Context, id string) error
	DeleteExpired(ctx context.Context) error
}

type PostgresSessionRepository struct {
	db *sql.DB
}

func NewPostgresSessionRepository(db *sql.DB) *PostgresSessionRepository {
	return &PostgresSessionRepository{db: db}
}

func (r *PostgresSessionRepository) Create(ctx context.Context, session domain.AdminSession) error {
	const q = `
INSERT INTO admin_sessions (id, user_id, csrf_secret, expires_at, created_at)
VALUES ($1,$2,$3,$4,$5)`
	_, err := r.db.ExecContext(ctx, q, session.ID, session.UserID, session.CSRFSecret, session.ExpiresAt, session.CreatedAt)
	if err != nil {
		return fmt.Errorf("create session: %v", err)
	}
	return nil
}

func (r *PostgresSessionRepository) GetByID(ctx context.Context, id string) (domain.AdminSession, error) {
	const q = `
SELECT id, user_id, csrf_secret, expires_at, created_at
FROM admin_sessions WHERE id = $1`
	var s domain.AdminSession
	err := r.db.QueryRowContext(ctx, q, id).Scan(&s.ID, &s.UserID, &s.CSRFSecret, &s.ExpiresAt, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AdminSession{}, ErrNotFound
	}
	if err != nil {
		return domain.AdminSession{}, fmt.Errorf("get session: %v", err)
	}
	return s, nil
}

func (r *PostgresSessionRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete session: %v", err)
	}
	return nil
}

func (r *PostgresSessionRepository) DeleteExpired(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at < $1`, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delete expired sessions: %v", err)
	}
	return nil
}

type MemorySessionRepository struct {
	sessions map[string]domain.AdminSession
}

func NewMemorySessionRepository() *MemorySessionRepository {
	return &MemorySessionRepository{sessions: map[string]domain.AdminSession{}}
}

func (r *MemorySessionRepository) Create(_ context.Context, session domain.AdminSession) error {
	r.sessions[session.ID] = session
	return nil
}

func (r *MemorySessionRepository) GetByID(_ context.Context, id string) (domain.AdminSession, error) {
	s, ok := r.sessions[id]
	if !ok {
		return domain.AdminSession{}, ErrNotFound
	}
	return s, nil
}

func (r *MemorySessionRepository) Delete(_ context.Context, id string) error {
	delete(r.sessions, id)
	return nil
}

func (r *MemorySessionRepository) DeleteExpired(_ context.Context) error {
	now := time.Now().UTC()
	for id, s := range r.sessions {
		if s.ExpiresAt.Before(now) {
			delete(r.sessions, id)
		}
	}
	return nil
}
