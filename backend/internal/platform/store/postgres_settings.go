package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// defaultSeasonKey is the app_settings row holding the admin's pinned season
// (R9.7/D77). Its absence is meaningful: the public board falls back to the
// season whose dates cover today.
const defaultSeasonKey = "default_season_id"

func (p *PostgresStore) DefaultSeasonID(ctx context.Context) (string, error) {
	var id string
	err := p.pool.QueryRow(ctx,
		`SELECT value FROM app_settings WHERE key = $1`, defaultSeasonKey).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (p *PostgresStore) SetDefaultSeasonID(ctx context.Context, seasonID string) error {
	if seasonID == "" {
		_, err := p.pool.Exec(ctx,
			`DELETE FROM app_settings WHERE key = $1`, defaultSeasonKey)
		return err
	}
	_, err := p.pool.Exec(ctx, `
INSERT INTO app_settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		defaultSeasonKey, seasonID)
	return err
}
