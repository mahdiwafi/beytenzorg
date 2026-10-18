package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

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

// The match insert is shared by RecordMatch and the RecordMatches batch. Its
// column list and placeholder list sit together so a new column cannot be
// added to one without the other — a mismatch is a Postgres error that the
// in-memory store's tests can never see.
const (
	matchInsertCols = `(id, season_id, event_id, source, external_id,
                     a_user_id, a_name, b_user_id, b_name, a_score, stage,
                     play_order, played_at, a_points, b_points, created_at)`
	matchInsertValues = `($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`
)

// RecordMatch writes one match row. It is the season's source of truth (R9.1),
// and it is written once and atomically: the ratings that follow from it belong
// to the rebuild (R9.5), which recomputes them from the matches alone.
func (p *PostgresStore) RecordMatch(ctx context.Context, m domain.MatchResult) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO matches `+matchInsertCols+`
VALUES `+matchInsertValues,
		m.ID, m.SeasonID, m.EventID, m.Source, m.ExternalID,
		m.A.UserID, m.A.Name, m.B.UserID, m.B.Name, m.ScoreA, m.Stage,
		m.PlayOrder, nullTime(m.PlayedAt), m.APoints, m.BPoints, m.CreatedAt)
	if isUniqueViolation(err) {
		return domain.ErrMatchExists
	}
	if isFKViolation(err) {
		return domain.ErrNotFound
	}
	return err
}

// RecordMatches records a whole bracket's results in one roundtrip (R10.4).
// The upsert never adds a second row: only the bracket-owned fields (stage,
// play order and score) are refreshed, which is what heals rows written before
// stages existed and results recorded under older draw rules (R10.2/R10.4).
// `xmax = 0` tells an insert from an update, so the
// old row count is the number of new matches. A sync of a 119-match bracket
// therefore costs one statement per match pipelined in one batch instead of
// three sequential roundtrips each — the difference between a request that
// finishes and one the platform answers with 503.
func (p *PostgresStore) RecordMatches(ctx context.Context, matches []domain.MatchResult) (int, error) {
	if len(matches) == 0 {
		return 0, nil
	}
	batch := &pgx.Batch{}
	for _, m := range matches {
		batch.Queue(`
INSERT INTO matches `+matchInsertCols+`
VALUES `+matchInsertValues+`
ON CONFLICT (source, external_id) WHERE external_id <> ''
DO UPDATE SET stage = EXCLUDED.stage, play_order = EXCLUDED.play_order,
              a_score = EXCLUDED.a_score, played_at = EXCLUDED.played_at,
              a_points = EXCLUDED.a_points, b_points = EXCLUDED.b_points
RETURNING (xmax = 0)`,
			m.ID, m.SeasonID, m.EventID, m.Source, m.ExternalID,
			m.A.UserID, m.A.Name, m.B.UserID, m.B.Name, m.ScoreA, m.Stage,
			m.PlayOrder, nullTime(m.PlayedAt), m.APoints, m.BPoints, m.CreatedAt)
	}
	br := p.pool.SendBatch(ctx, batch)
	applied := 0
	for range matches {
		var inserted bool
		if err := br.QueryRow().Scan(&inserted); err != nil {
			_ = br.Close()
			return 0, err
		}
		if inserted {
			applied++
		}
	}
	if err := br.Close(); err != nil {
		return 0, err
	}
	return applied, nil
}

// DeleteMatches removes recorded matches by (source, external id) in one
// statement, returning how many existed. It is how a scoreless no-show that an
// older rule had rated leaves the replay (R10.4).
func (p *PostgresStore) DeleteMatches(ctx context.Context, source string, externalIDs []string) (int, error) {
	if len(externalIDs) == 0 {
		return 0, nil
	}
	tag, err := p.pool.Exec(ctx,
		`DELETE FROM matches WHERE source = $1 AND external_id = ANY($2)`,
		source, externalIDs)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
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
	batch := &pgx.Batch{}
	for _, r := range ratings {
		batch.Queue(`
INSERT INTO player_ratings (season_id, user_id, rating, games, wins, losses, draws, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			r.SeasonID, r.UserID, r.Rating, r.Games, r.Wins, r.Losses, r.Draws, r.UpdatedAt)
	}
	if batch.Len() > 0 {
		br := tx.SendBatch(ctx, batch)
		for range ratings {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return err
			}
		}
		if err := br.Close(); err != nil {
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

	batch := &pgx.Batch{}
	for _, d := range deltas {
		batch.Queue(
			`UPDATE matches SET a_rp_delta = $2, b_rp_delta = $3 WHERE id = $1`,
			d.MatchID, d.A, d.B)
	}
	br := tx.SendBatch(ctx, batch)
	for range deltas {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return err
		}
	}
	if err := br.Close(); err != nil {
		return err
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
       played_at, a_points, b_points, a_rp_delta, b_rp_delta, created_at
FROM matches WHERE source = $1 AND external_id = $2`, source, externalID)
	return scanMatch(row)
}

// UpdateMatchOrdering refreshes an existing match's stage, play order,
// recorded time and round totals (R10.2/D57/R11.2/R8.7); a re-sync uses it to
// heal rows recorded before any of those were stored.
func (p *PostgresStore) UpdateMatchOrdering(ctx context.Context, matchID, stage string, playOrder int64, playedAt time.Time, aPoints, bPoints int) error {
	tag, err := p.pool.Exec(ctx,
		`UPDATE matches SET stage = $2, play_order = $3, played_at = $4, a_points = $5, b_points = $6 WHERE id = $1`,
		matchID, stage, playOrder, nullTime(playedAt), aPoints, bPoints)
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
       played_at, a_points, b_points, a_rp_delta, b_rp_delta, created_at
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
	var playedAt *time.Time
	if err := row.Scan(&m.ID, &m.SeasonID, &m.EventID, &m.Source, &m.ExternalID,
		&m.A.UserID, &m.A.Name, &m.B.UserID, &m.B.Name, &m.ScoreA, &m.Stage, &m.PlayOrder,
		&playedAt, &m.APoints, &m.BPoints, &m.ARPDelta, &m.BRPDelta, &m.CreatedAt); err != nil {
		return domain.MatchResult{}, mapNoRows(err)
	}
	if playedAt != nil {
		m.PlayedAt = *playedAt
	}
	return m, nil
}

// nullTime writes a zero time as SQL NULL, so a match with no bracket timestamp
// does not claim to have been played in year 1.
func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
