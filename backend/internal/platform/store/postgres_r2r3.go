package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- seasons (R2) ---

func (p *PostgresStore) CreateSeason(ctx context.Context, s domain.Season) (domain.Season, error) {
	_, err := p.pool.Exec(ctx, `
INSERT INTO seasons (id, name, starts_at, ends_at, created_at)
VALUES ($1, $2, $3, $4, $5)`,
		s.ID, s.Name, s.StartsAt, s.EndsAt, s.CreatedAt)
	if isUniqueViolation(err) {
		return domain.Season{}, domain.ErrSeasonNameTaken
	}
	return s, err
}

func (p *PostgresStore) GetSeason(ctx context.Context, id string) (domain.Season, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, name, starts_at, ends_at, created_at FROM seasons WHERE id = $1`, id)
	var s domain.Season
	if err := row.Scan(&s.ID, &s.Name, &s.StartsAt, &s.EndsAt, &s.CreatedAt); err != nil {
		return domain.Season{}, mapNoRows(err)
	}
	return s, nil
}

func (p *PostgresStore) ListSeasons(ctx context.Context) ([]domain.Season, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, name, starts_at, ends_at, created_at FROM seasons ORDER BY starts_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Season{}
	for rows.Next() {
		var s domain.Season
		if err := rows.Scan(&s.ID, &s.Name, &s.StartsAt, &s.EndsAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- events (R2) ---

func (p *PostgresStore) CreateEvent(ctx context.Context, e domain.Event) (domain.Event, error) {
	if e.DeckSize < 1 {
		e.DeckSize = 1 // events are 1G unless told otherwise
	}
	_, err := p.pool.Exec(ctx, `
INSERT INTO events (id, season_id, name, date, location, notes, price_idr, deck_size, status, is_rated, join_code, challonge_url, challonge_tournament_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		e.ID, e.SeasonID, e.Name, e.Date, e.Location, e.Notes, e.PriceIDR, e.DeckSize,
		string(e.Status), e.IsRated, e.JoinCode, e.ChallongeURL, e.ChallongeTournamentID, e.CreatedAt)
	if isFKViolation(err) {
		return domain.Event{}, domain.ErrNotFound // referenced season does not exist
	}
	if isUniqueViolation(err) {
		return domain.Event{}, p.whichEventConflict(ctx, e)
	}
	return e, err
}

// whichEventConflict names the uniqueness rule a failed write broke. Only two
// can fire on this table: the join code (uq_event_join_code) and the primary
// key. The code is the one a caller can do something about — it mints another.
func (p *PostgresStore) whichEventConflict(ctx context.Context, e domain.Event) error {
	if e.JoinCode != "" {
		if _, err := p.GetEventByJoinCode(ctx, e.JoinCode); err == nil {
			return domain.ErrJoinCodeTaken
		}
	}
	return domain.ErrInvalidInput
}

// GetEventByJoinCode is the public resolver's read (R2.4): a share link carries
// nothing but the code, so this is the only way in without an account.
func (p *PostgresStore) GetEventByJoinCode(ctx context.Context, code string) (domain.Event, error) {
	row := p.pool.QueryRow(ctx, `
SELECT e.id, e.season_id, s.name, e.name, e.date, e.location, e.notes,
       e.price_idr, e.deck_size, e.status, e.is_rated, e.join_code, e.challonge_url, e.challonge_tournament_id, e.created_at
FROM events e JOIN seasons s ON s.id = e.season_id
WHERE e.join_code = $1 AND e.join_code <> ''`, code)
	return scanEvent(row)
}

func (p *PostgresStore) GetEvent(ctx context.Context, id string) (domain.Event, error) {
	row := p.pool.QueryRow(ctx, `
SELECT e.id, e.season_id, s.name, e.name, e.date, e.location, e.notes,
       e.price_idr, e.deck_size, e.status, e.is_rated, e.join_code, e.challonge_url, e.challonge_tournament_id, e.created_at
FROM events e JOIN seasons s ON s.id = e.season_id
WHERE e.id = $1`, id)
	return scanEvent(row)
}

// ListEventsBySeason returns one season's events in date order — the outer loop
// of the rebuild, which folds each event's matches before moving to the next
// (R9.5). Ties break on id so the fold is reproducible.
func (p *PostgresStore) ListEventsBySeason(ctx context.Context, seasonID string) ([]domain.Event, error) {
	rows, err := p.pool.Query(ctx, `
SELECT e.id, e.season_id, s.name, e.name, e.date, e.location, e.notes,
       e.price_idr, e.deck_size, e.status, e.is_rated, e.join_code, e.challonge_url, e.challonge_tournament_id, e.created_at
FROM events e JOIN seasons s ON s.id = e.season_id
WHERE e.season_id = $1
ORDER BY e.date, e.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *PostgresStore) ListEvents(ctx context.Context) ([]domain.Event, error) {
	rows, err := p.pool.Query(ctx, `
SELECT e.id, e.season_id, s.name, e.name, e.date, e.location, e.notes,
       e.price_idr, e.deck_size, e.status, e.is_rated, e.join_code, e.challonge_url, e.challonge_tournament_id, e.created_at
FROM events e JOIN seasons s ON s.id = e.season_id
ORDER BY e.date`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *PostgresStore) UpdateEvent(ctx context.Context, e domain.Event) error {
	tag, err := p.pool.Exec(ctx, `
UPDATE events SET season_id = $2, name = $3, date = $4, location = $5, notes = $6,
       price_idr = $7, deck_size = $8, status = $9, is_rated = $10, join_code = $11,
       challonge_url = $12, challonge_tournament_id = $13
WHERE id = $1`,
		e.ID, e.SeasonID, e.Name, e.Date, e.Location, e.Notes, e.PriceIDR, e.DeckSize,
		string(e.Status), e.IsRated, e.JoinCode, e.ChallongeURL, e.ChallongeTournamentID)
	if err != nil {
		if isUniqueViolation(err) {
			return p.whichEventConflict(ctx, e)
		}
		if isFKViolation(err) {
			return domain.ErrNotFound // the target season does not exist
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// EventHasMatches reports whether any synced result is stamped with this event.
func (p *PostgresStore) EventHasMatches(ctx context.Context, eventID string) (bool, error) {
	var exists bool
	err := p.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM matches WHERE event_id = $1)`, eventID).Scan(&exists)
	return exists, err
}

func scanEvent(row pgx.Row) (domain.Event, error) {
	var e domain.Event
	var url *string
	if err := row.Scan(&e.ID, &e.SeasonID, &e.SeasonName, &e.Name, &e.Date, &e.Location,
		&e.Notes, &e.PriceIDR, &e.DeckSize, &e.Status, &e.IsRated, &e.JoinCode, &url,
		&e.ChallongeTournamentID, &e.CreatedAt); err != nil {
		return domain.Event{}, mapNoRows(err)
	}
	e.ChallongeURL = url
	return e, nil
}

// --- registrations (R3) ---

func (p *PostgresStore) CreateRegistration(ctx context.Context, r domain.Registration) (domain.Registration, error) {
	_, err := p.pool.Exec(ctx, `
INSERT INTO registrations (id, event_id, user_id, status, proof_code, admin_note, checkin_mark, at_desk_at, challonge_participant_id, created_at, confirmed_at, created_by_user_id, attendance_by_user_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF($12, ''), NULLIF($13, ''))`,
		r.ID, r.EventID, r.UserID, string(r.Status), r.ProofCode, r.AdminNote, string(r.CheckinMark),
		r.AtDeskAt, r.ChallongeParticipantID, r.CreatedAt, r.ConfirmedAt, r.CreatedByUserID, r.AttendanceByUserID)
	if isUniqueViolation(err) {
		// Either the (event,user) pair or the proof code already exists.
		if _, dup := p.GetRegistrationByEventUser(ctx, r.EventID, r.UserID); dup == nil {
			return domain.Registration{}, domain.ErrAlreadyRegistered
		}
		return domain.Registration{}, domain.ErrProofCodeTaken
	}
	if isFKViolation(err) {
		return domain.Registration{}, domain.ErrNotFound // event or user missing
	}
	return r, err
}

func (p *PostgresStore) GetRegistrationByID(ctx context.Context, id string) (domain.Registration, error) {
	row := p.pool.QueryRow(ctx, `
SELECT `+registrationColumns+`
FROM registrations WHERE id = $1`, id)
	return scanRegistration(row)
}

func (p *PostgresStore) GetRegistrationByEventUser(ctx context.Context, eventID, userID string) (domain.Registration, error) {
	row := p.pool.QueryRow(ctx, `
SELECT `+registrationColumns+`
FROM registrations WHERE event_id = $1 AND user_id = $2`, eventID, userID)
	return scanRegistration(row)
}

func (p *PostgresStore) ListRegistrationsByUser(ctx context.Context, userID string) ([]domain.Registration, error) {
	rows, err := p.pool.Query(ctx, `
SELECT `+registrationColumns+`
FROM registrations WHERE user_id = $1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Registration{}
	for rows.Next() {
		r, err := scanRegistration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *PostgresStore) UpdateRegistration(ctx context.Context, r domain.Registration) error {
	return p.writeRegistration(ctx, r, nil)
}

// UpdateRegistrationIfStatus is the desk's write (R5.12). The status guard is a
// second condition on the same UPDATE, so the check and the write are one
// statement: a desk that read `registered` cannot overwrite a row another desk
// has already confirmed.
func (p *PostgresStore) UpdateRegistrationIfStatus(ctx context.Context, r domain.Registration, allowed []domain.RegistrationStatus) error {
	return p.writeRegistration(ctx, r, allowed)
}

func (p *PostgresStore) writeRegistration(ctx context.Context, r domain.Registration, allowed []domain.RegistrationStatus) error {
	// An empty guard would write nothing, so it is the same as no guard.
	var guard any
	if len(allowed) > 0 {
		statuses := make([]string, 0, len(allowed))
		for _, a := range allowed {
			statuses = append(statuses, string(a))
		}
		guard = statuses
	}
	tag, err := p.pool.Exec(ctx, `
UPDATE registrations SET status = $2, proof_code = $3, admin_note = $4, checkin_mark = $5, at_desk_at = $6, confirmed_at = $7, challonge_participant_id = $8, created_by_user_id = NULLIF($9, ''), attendance_by_user_id = NULLIF($10, '')
WHERE id = $1 AND ($11::text[] IS NULL OR status = ANY($11))`,
		r.ID, string(r.Status), r.ProofCode, r.AdminNote, string(r.CheckinMark), r.AtDeskAt, r.ConfirmedAt, r.ChallongeParticipantID, r.CreatedByUserID, r.AttendanceByUserID, guard)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM registrations WHERE id = $1)`, r.ID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return domain.ErrNotFound
		}
		return domain.ErrRegistrationChanged
	}
	return nil
}

// GetRegistrationByProofCode resolves the code a participant shows at the desk.
// The code is unique (uq_reg_proof), so this can never be ambiguous.
func (p *PostgresStore) GetRegistrationByProofCode(ctx context.Context, code string) (domain.Registration, error) {
	row := p.pool.QueryRow(ctx, `
SELECT `+registrationColumns+`
FROM registrations WHERE proof_code = $1`, code)
	return scanRegistration(row)
}

// registrationColumns is the one column list every registration read selects.
// scanRegistration reads exactly these, in this order, and the two live side by
// side so a new field cannot be scanned but forgotten in one query — which is
// how the admin queue broke on Postgres while the in-memory store stayed green
// (D55 added checkin_mark to four of five SELECTs).
const registrationColumns = `id, event_id, user_id, status, proof_code, admin_note, checkin_mark, at_desk_at, challonge_participant_id, created_at, confirmed_at, COALESCE(created_by_user_id, ''), COALESCE(attendance_by_user_id, '')`

func scanRegistration(row pgx.Row) (domain.Registration, error) {
	var r domain.Registration
	if err := row.Scan(&r.ID, &r.EventID, &r.UserID, &r.Status, &r.ProofCode,
		&r.AdminNote, &r.CheckinMark, &r.AtDeskAt, &r.ChallongeParticipantID, &r.CreatedAt, &r.ConfirmedAt,
		&r.CreatedByUserID, &r.AttendanceByUserID); err != nil {
		return domain.Registration{}, mapNoRows(err)
	}
	return r, nil
}

// --- helpers ---

func mapNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func isFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
