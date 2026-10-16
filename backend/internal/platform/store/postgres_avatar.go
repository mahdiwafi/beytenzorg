package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- avatars (R11.3), postgres ---

// SetUserAvatar stores (or replaces) one account's avatar.
func (p *PostgresStore) SetUserAvatar(ctx context.Context, userID string, photo []byte, contentType string) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO user_avatars (user_id, photo, content_type, created_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (user_id) DO UPDATE SET
    photo = EXCLUDED.photo, content_type = EXCLUDED.content_type, created_at = now()`,
		userID, photo, contentType)
	if isFKViolation(err) {
		return domain.ErrNotFound
	}
	return err
}

// HasUserAvatar answers for one player without reading the image itself — the
// leaderboard reads a whole board at once and joins the table instead (R9.3).
func (p *PostgresStore) HasUserAvatar(ctx context.Context, userID string) (bool, error) {
	var ok bool
	err := p.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM user_avatars WHERE user_id = $1)`, userID).Scan(&ok)
	return ok, err
}

func (p *PostgresStore) UserAvatar(ctx context.Context, userID string) ([]byte, string, error) {
	var photo []byte
	var ct string
	err := p.pool.QueryRow(ctx,
		`SELECT photo, content_type FROM user_avatars WHERE user_id = $1`, userID).Scan(&photo, &ct)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", domain.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	return photo, ct, nil
}
