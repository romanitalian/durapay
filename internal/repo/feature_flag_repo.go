package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/featureflag"
)

type FeatureFlagRepository interface {
	featureflag.Store
	List(ctx context.Context) ([]domain.FeatureFlag, error)
	Set(ctx context.Context, name string, enabled bool, updatedBy string) error
	Get(ctx context.Context, name string) (domain.FeatureFlag, error)
}

type PostgresFeatureFlagRepository struct {
	db        *sql.DB
	defaultOn bool
}

func NewPostgresFeatureFlagRepository(db *sql.DB, defaultOn bool) *PostgresFeatureFlagRepository {
	return &PostgresFeatureFlagRepository{db: db, defaultOn: defaultOn}
}

func (r *PostgresFeatureFlagRepository) Enabled(flag string) bool {
	f, err := r.Get(context.Background(), flag)
	if err != nil {
		return r.defaultOn
	}
	return f.Enabled
}

func (r *PostgresFeatureFlagRepository) List(ctx context.Context) ([]domain.FeatureFlag, error) {
	const q = `SELECT name, enabled, updated_at, updated_by FROM feature_flags ORDER BY name ASC`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list feature flags: %v", err)
	}
	defer rows.Close()
	out := make([]domain.FeatureFlag, 0)
	for rows.Next() {
		var f domain.FeatureFlag
		if scanErr := rows.Scan(&f.Name, &f.Enabled, &f.UpdatedAt, &f.UpdatedBy); scanErr != nil {
			return nil, fmt.Errorf("list feature flags scan: %v", scanErr)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list feature flags rows: %v", err)
	}
	return out, nil
}

func (r *PostgresFeatureFlagRepository) Get(ctx context.Context, name string) (domain.FeatureFlag, error) {
	const q = `SELECT name, enabled, updated_at, updated_by FROM feature_flags WHERE name = $1`
	var f domain.FeatureFlag
	err := r.db.QueryRowContext(ctx, q, name).Scan(&f.Name, &f.Enabled, &f.UpdatedAt, &f.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FeatureFlag{}, ErrNotFound
	}
	if err != nil {
		return domain.FeatureFlag{}, fmt.Errorf("get feature flag: %v", err)
	}
	return f, nil
}

func (r *PostgresFeatureFlagRepository) Set(ctx context.Context, name string, enabled bool, updatedBy string) error {
	const q = `
INSERT INTO feature_flags (name, enabled, updated_at, updated_by)
VALUES ($1,$2,$3,$4)
ON CONFLICT (name) DO UPDATE SET enabled = EXCLUDED.enabled, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`
	_, err := r.db.ExecContext(ctx, q, name, enabled, time.Now().UTC(), updatedBy)
	if err != nil {
		return fmt.Errorf("set feature flag: %v", err)
	}
	return nil
}

type MemoryFeatureFlagRepository struct {
	defaultOn bool
	flags     map[string]domain.FeatureFlag
}

func NewMemoryFeatureFlagRepository(defaultOn bool) *MemoryFeatureFlagRepository {
	return &MemoryFeatureFlagRepository{
		defaultOn: defaultOn,
		flags:     map[string]domain.FeatureFlag{},
	}
}

func (r *MemoryFeatureFlagRepository) Enabled(flag string) bool {
	f, ok := r.flags[flag]
	if !ok {
		return r.defaultOn
	}
	return f.Enabled
}

func (r *MemoryFeatureFlagRepository) List(_ context.Context) ([]domain.FeatureFlag, error) {
	out := make([]domain.FeatureFlag, 0, len(r.flags))
	for _, f := range r.flags {
		out = append(out, f)
	}
	return out, nil
}

func (r *MemoryFeatureFlagRepository) Get(_ context.Context, name string) (domain.FeatureFlag, error) {
	f, ok := r.flags[name]
	if !ok {
		return domain.FeatureFlag{}, ErrNotFound
	}
	return f, nil
}

func (r *MemoryFeatureFlagRepository) Set(_ context.Context, name string, enabled bool, updatedBy string) error {
	r.flags[name] = domain.FeatureFlag{
		Name:      name,
		Enabled:   enabled,
		UpdatedAt: time.Now().UTC(),
		UpdatedBy: updatedBy,
	}
	return nil
}
