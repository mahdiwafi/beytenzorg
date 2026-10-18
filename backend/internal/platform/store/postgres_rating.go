package store

import (
	"context"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- rank points & standings (R8/R9), postgres ---

const ratingCols = `r.season_id, r.user_id, u.username, (a.user_id IS NOT NULL), r.rating,
       r.games, r.wins, r.losses, r.draws, r.updated_at`

// ratingFrom joins the user (for the username) and the avatar table (for
// whether the board and a profile should point at an avatar image, R9.3/R11.3).
const ratingFrom = `FROM player_ratings r
JOIN users u ON u.id = r.user_id
LEFT JOIN user_avatars a ON a.user_id = r.user_id`

func (p *PostgresStore) GetPlayerRating(ctx context.Context, seasonID, userID string) (domain.PlayerRating, error) {
	row := p.pool.QueryRow(ctx, `
SELECT `+ratingCols+`
`+ratingFrom+`
WHERE r.season_id = $1 AND r.user_id = $2`, seasonID, userID)
	return scanRating(row)
}

func (p *PostgresStore) ListSeasonRatings(ctx context.Context, seasonID string) ([]domain.PlayerRating, error) {
	rows, err := p.pool.Query(ctx, `
SELECT `+ratingCols+`
`+ratingFrom+`
WHERE r.season_id = $1
ORDER BY r.rating DESC, u.username`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PlayerRating{}
	for rows.Next() {
		r, err := scanRating(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordMatch writes one match row. It is the season's source of truth (R9.1),
// and it is written once and atomically: the ratings that follow from it belong
// to the rebuild (R9.5), which recomputes them from the matches alone.
func (p *PostgresStore) RecordMatch(ctx context.Context, m domain.MatchResult) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO matches (id, season_id, event_id, source, external_id,
                     a_user_id, a_name, b_user_id, b_name, a_score, stage,
                     play_order, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		m.ID, m.SeasonID, m.EventID, m.Source, m.ExternalID,
		m.A.UserID, m.A.Name, m.B.UserID, m.B.Name, m.ScoreA, m.Stage,
		m.PlayOrder, m.CreatedAt)
	if isUniqueViolation(err) {
		return domain.ErrMatchExists
	}
	if isFKViolation(err) {
		return domain.ErrNotFound
	}
	return err
}

// ReplaceSeasonRatings makes the season's rating rows exactly `ratings`. The
// delete-and-insert pair is one transaction so a reader never sees a half-built
// board, and it is what lets a rebuild drop a player whose matches are gone.
func (p *PostgresStore) ReplaceSeasonRatings(ctx context.Context, seasonID string, ratings []domain.PlayerRating) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op once committed

	if _, err := tx.Exec(ctx, `DELETE FROM player_ratings WHERE season_id = $1`, seasonID); err != nil {
		return err
	}
	for _, r := range ratings {
		if _, err := tx.Exec(ctx, `
INSERT INTO player_ratings (season_id, user_id, rating, games, wins, losses, draws, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			r.SeasonID, r.UserID, r.Rating, r.Games, r.Wins, r.Losses, r.Draws, r.UpdatedAt); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetMatchRPDeltas stamps the replay's ±RP onto the matches it came from. One
// transaction, because the numbers are one season's worth of history (R11.2).
func (p *PostgresStore) SetMatchRPDeltas(ctx context.Context, deltas []domain.MatchDelta) error {
	if len(deltas) == 0 {
		return nil
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op once committed

	for _, d := range deltas {
		if _, err := tx.Exec(ctx,
			`UPDATE matches SET a_rp_delta = $2, b_rp_delta = $3 WHERE id = $1`,
			d.MatchID, d.A, d.B); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *PostgresStore) GetMatchByExternalID(ctx context.Context, source, externalID string) (domain.MatchResult, error) {
	if externalID == "" {
		return domain.MatchResult{}, domain.ErrNotFound
	}
	row := p.pool.QueryRow(ctx, `
SELECT id, season_id, event_id, source, external_id,
       a_user_id, a_name, b_user_id, b_name, a_score, stage, play_order,
       a_rp_delta, b_rp_delta, created_at
FROM matches WHERE source = $1 AND external_id = $2`, source, externalID)
	return scanMatch(row)
}

// UpdateMatchOrdering refreshes an existing match's stage and play order
// (R10.2/D57); a re-sync uses it to heal rows recorded before stages existed.
func (p *PostgresStore) UpdateMatchOrdering(ctx context.Context, matchID, stage string, playOrder int64) error {
	tag, err := p.pool.Exec(ctx,
		`UPDATE matches SET stage = $2, play_order = $3 WHERE id = $1`,
		matchID, stage, playOrder)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *PostgresStore) ListMatchesBySeason(ctx context.Context, seasonID string) ([]domain.MatchResult, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, season_id, event_id, source, external_id,
       a_user_id, a_name, b_user_id, b_name, a_score, stage, play_order,
       a_rp_delta, b_rp_delta, created_at
FROM matches WHERE season_id = $1 ORDER BY event_id, stage, play_order, id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MatchResult{}
	for rows.Next() {
		m, err := scanMatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func scanRating(row interface{ Scan(...any) error }) (domain.PlayerRating, error) {
	var r domain.PlayerRating
	if err := row.Scan(&r.SeasonID, &r.UserID, &r.Username, &r.HasAvatar, &r.Rating,
		&r.Games, &r.Wins, &r.Losses, &r.Draws, &r.UpdatedAt); err != nil {
		return domain.PlayerRating{}, mapNoRows(err)
	}
	return r, nil
}

func scanMatch(row interface{ Scan(...any) error }) (domain.MatchResult, error) {
	var m domain.MatchResult
	if err := row.Scan(&m.ID, &m.SeasonID, &m.EventID, &m.Source, &m.ExternalID,
		&m.A.UserID, &m.A.Name, &m.B.UserID, &m.B.Name, &m.ScoreA, &m.Stage, &m.PlayOrder,
		&m.ARPDelta, &m.BRPDelta, &m.CreatedAt); err != nil {
		return domain.MatchResult{}, mapNoRows(err)
	}
	return m, nil
}
