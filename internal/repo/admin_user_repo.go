package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
)

type AdminUserRepository interface {
	Create(ctx context.Context, user domain.AdminUser) error
	GetByID(ctx context.Context, id string) (domain.AdminUser, error)
	GetByEmail(ctx context.Context, email string) (domain.AdminUser, error)
	List(ctx context.Context) ([]domain.AdminUser, error)
	Update(ctx context.Context, user domain.AdminUser) error
	Count(ctx context.Context) (int, error)
	UpsertByEmail(ctx context.Context, user domain.AdminUser) (domain.AdminUser, error)
}

type PostgresAdminUserRepository struct {
	db *sql.DB
}

func NewPostgresAdminUserRepository(db *sql.DB) *PostgresAdminUserRepository {
	return &PostgresAdminUserRepository{db: db}
}

func (r *PostgresAdminUserRepository) Create(ctx context.Context, user domain.AdminUser) error {
	const q = `
INSERT INTO admin_users (id, email, password_hash, role, active, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)`
	_, err := r.db.ExecContext(ctx, q,
		user.ID, user.Email, user.PasswordHash, user.Role, user.Active, user.CreatedAt, user.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create admin user: %v", err)
	}
	return nil
}

func (r *PostgresAdminUserRepository) GetByID(ctx context.Context, id string) (domain.AdminUser, error) {
	const q = `
SELECT id, email, password_hash, role, active, created_at, updated_at
FROM admin_users WHERE id = $1`
	return r.scanOne(ctx, q, id)
}

func (r *PostgresAdminUserRepository) GetByEmail(ctx context.Context, email string) (domain.AdminUser, error) {
	const q = `
SELECT id, email, password_hash, role, active, created_at, updated_at
FROM admin_users WHERE email = $1`
	return r.scanOne(ctx, q, email)
}

func (r *PostgresAdminUserRepository) scanOne(ctx context.Context, q string, arg any) (domain.AdminUser, error) {
	var u domain.AdminUser
	err := r.db.QueryRowContext(ctx, q, arg).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Active, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AdminUser{}, ErrNotFound
	}
	if err != nil {
		return domain.AdminUser{}, fmt.Errorf("get admin user: %v", err)
	}
	return u, nil
}

func (r *PostgresAdminUserRepository) List(ctx context.Context) ([]domain.AdminUser, error) {
	const q = `
SELECT id, email, password_hash, role, active, created_at, updated_at
FROM admin_users ORDER BY created_at ASC`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list admin users: %v", err)
	}
	defer rows.Close()
	out := make([]domain.AdminUser, 0)
	for rows.Next() {
		var u domain.AdminUser
		if scanErr := rows.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Active, &u.CreatedAt, &u.UpdatedAt); scanErr != nil {
			return nil, fmt.Errorf("list admin users scan: %v", scanErr)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list admin users rows: %v", err)
	}
	return out, nil
}

func (r *PostgresAdminUserRepository) Update(ctx context.Context, user domain.AdminUser) error {
	const q = `
UPDATE admin_users
SET email = $2, password_hash = $3, role = $4, active = $5, updated_at = $6
WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, user.ID, user.Email, user.PasswordHash, user.Role, user.Active, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("update admin user: %v", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update admin user rows: %v", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresAdminUserRepository) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM admin_users`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count admin users: %v", err)
	}
	return n, nil
}

func (r *PostgresAdminUserRepository) UpsertByEmail(ctx context.Context, user domain.AdminUser) (domain.AdminUser, error) {
	existing, err := r.GetByEmail(ctx, user.Email)
	if err == nil {
		existing.Role = user.Role
		existing.Active = user.Active
		if user.PasswordHash != "" {
			existing.PasswordHash = user.PasswordHash
		}
		if updateErr := r.Update(ctx, existing); updateErr != nil {
			return domain.AdminUser{}, updateErr
		}
		return r.GetByEmail(ctx, user.Email)
	}
	if !errors.Is(err, ErrNotFound) {
		return domain.AdminUser{}, err
	}
	if createErr := r.Create(ctx, user); createErr != nil {
		return domain.AdminUser{}, createErr
	}
	return user, nil
}

type MemoryAdminUserRepository struct {
	users map[string]domain.AdminUser
}

func NewMemoryAdminUserRepository() *MemoryAdminUserRepository {
	return &MemoryAdminUserRepository{users: map[string]domain.AdminUser{}}
}

func (r *MemoryAdminUserRepository) Create(_ context.Context, user domain.AdminUser) error {
	for _, u := range r.users {
		if u.Email == user.Email {
			return fmt.Errorf("email already exists")
		}
	}
	r.users[user.ID] = user
	return nil
}

func (r *MemoryAdminUserRepository) GetByID(_ context.Context, id string) (domain.AdminUser, error) {
	u, ok := r.users[id]
	if !ok {
		return domain.AdminUser{}, ErrNotFound
	}
	return u, nil
}

func (r *MemoryAdminUserRepository) GetByEmail(_ context.Context, email string) (domain.AdminUser, error) {
	for _, u := range r.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.AdminUser{}, ErrNotFound
}

func (r *MemoryAdminUserRepository) List(_ context.Context) ([]domain.AdminUser, error) {
	out := make([]domain.AdminUser, 0, len(r.users))
	for _, u := range r.users {
		out = append(out, u)
	}
	return out, nil
}

func (r *MemoryAdminUserRepository) Update(_ context.Context, user domain.AdminUser) error {
	if _, ok := r.users[user.ID]; !ok {
		return ErrNotFound
	}
	user.UpdatedAt = time.Now().UTC()
	r.users[user.ID] = user
	return nil
}

func (r *MemoryAdminUserRepository) Count(_ context.Context) (int, error) {
	return len(r.users), nil
}

func (r *MemoryAdminUserRepository) UpsertByEmail(ctx context.Context, user domain.AdminUser) (domain.AdminUser, error) {
	existing, err := r.GetByEmail(ctx, user.Email)
	if err == nil {
		existing.Role = user.Role
		existing.Active = user.Active
		if user.PasswordHash != "" {
			existing.PasswordHash = user.PasswordHash
		}
		_ = r.Update(ctx, existing)
		return existing, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return domain.AdminUser{}, err
	}
	_ = r.Create(ctx, user)
	return user, nil
}
