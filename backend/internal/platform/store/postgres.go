package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// PostgresStore implements Store on top of PostgreSQL.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgres connects, pings, and ensures the schema exists.
func NewPostgres(ctx context.Context, url string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	p := &PostgresStore{pool: pool}
	if err := p.ensureSchema(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return p, nil
}

func (p *PostgresStore) Close() { p.pool.Close() }

func (p *PostgresStore) ensureSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS users (
		    id            TEXT PRIMARY KEY,
		    email         TEXT NOT NULL UNIQUE,
		    username      TEXT NOT NULL UNIQUE,
		    password_hash TEXT NOT NULL DEFAULT '',
		    google_sub    TEXT,
		    role          TEXT NOT NULL,
		    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		// R1.2/D85 — a username is unique regardless of case. The UNIQUE
		// constraint above still catches exact duplicates; this functional
		// index closes the case-only gap ("wafi" vs "Wafi") at the database,
		// so simultaneous registrations cannot both win.
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_users_username_lower ON users (LOWER(username));`,
		// R1.7 — the account asked for a password reset (no email: the admin
		// list is where it surfaces).
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS password_reset_requested_at TIMESTAMPTZ;`,
		// R1.8/D60 — an admin disabled the account. NULL means active; the
		// account's registrations and matches are never touched.
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS disabled_at TIMESTAMPTZ;`,
		// R11.3 — one avatar per account, in its own table so the user rows a
		// scan reads never drag an image along (the deck-photo pattern, D18).
		// The image is login-only (D75): the board draws initials without a
		// session and fetches this image with a token.
		`CREATE TABLE IF NOT EXISTS user_avatars (
		    user_id      TEXT PRIMARY KEY REFERENCES users(id),
		    photo        BYTEA NOT NULL,
		    content_type TEXT NOT NULL,
		    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		`CREATE TABLE IF NOT EXISTS seasons (
		    id         TEXT PRIMARY KEY,
		    name       TEXT NOT NULL UNIQUE,
		    starts_at  TIMESTAMPTZ NOT NULL,
		    ends_at    TIMESTAMPTZ NOT NULL,
		    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		`CREATE TABLE IF NOT EXISTS events (
		    id                      TEXT PRIMARY KEY,
		    season_id               TEXT NOT NULL REFERENCES seasons(id),
		    name                    TEXT NOT NULL,
		    date                    TIMESTAMPTZ NOT NULL,
		    location                TEXT NOT NULL DEFAULT '',
		    notes                   TEXT NOT NULL DEFAULT '',
		    price_idr               BIGINT NOT NULL DEFAULT 0,
		    deck_size               BIGINT NOT NULL DEFAULT 1,
		    status                  TEXT NOT NULL,
		    is_rated                BOOLEAN NOT NULL DEFAULT false,
		    join_code               TEXT NOT NULL DEFAULT '',
		    challonge_url           TEXT,
		    challonge_tournament_id TEXT NOT NULL DEFAULT '',
		    created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		// Existing deployments created the table before deck_size existed.
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS deck_size BIGINT NOT NULL DEFAULT 1;`,
		// R2.4 stores the event's share code here. It is unique across events —
		// but only among events that have one, since pre-R2.4 rows default to
		// '' and a plain UNIQUE would let just one of them exist.
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS join_code TEXT NOT NULL DEFAULT '';`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_event_join_code ON events (join_code) WHERE join_code <> '';`,
		// R6 stores the two-stage bracket's Challonge id on the event.
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS challonge_tournament_id TEXT NOT NULL DEFAULT '';`,
		`CREATE TABLE IF NOT EXISTS registrations (
		    id                      TEXT PRIMARY KEY,
		    event_id                TEXT NOT NULL REFERENCES events(id),
		    user_id                 TEXT NOT NULL REFERENCES users(id),
		    status                  TEXT NOT NULL,
		    proof_code              TEXT NOT NULL,
		    admin_note              TEXT NOT NULL DEFAULT '',
		    checkin_mark            TEXT NOT NULL DEFAULT '',
		    at_desk_at              TIMESTAMPTZ,
		    challonge_participant_id TEXT NOT NULL DEFAULT '',
		    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
		    confirmed_at            TIMESTAMPTZ,
		    CONSTRAINT uq_reg_event_user UNIQUE (event_id, user_id),
		    CONSTRAINT uq_reg_proof    UNIQUE (proof_code)
		);`,
		// D55 stores the desk's verify mark (verified / arriving_late) here.
		`ALTER TABLE registrations ADD COLUMN IF NOT EXISTS checkin_mark TEXT NOT NULL DEFAULT '';`,
		// D107 stores the player's "I'm at the desk" arrival signal.
		`ALTER TABLE registrations ADD COLUMN IF NOT EXISTS at_desk_at TIMESTAMPTZ;`,
		// R6 stores the Challonge participant id on the registration.
		`ALTER TABLE registrations ADD COLUMN IF NOT EXISTS challonge_participant_id TEXT NOT NULL DEFAULT '';`,
		// R15/D108 — audit who acted when a family manager registered or marked
		// attendance for another account. user_id stays the member.
		`ALTER TABLE registrations ADD COLUMN IF NOT EXISTS created_by_user_id TEXT REFERENCES users(id);`,
		`ALTER TABLE registrations ADD COLUMN IF NOT EXISTS attendance_by_user_id TEXT REFERENCES users(id);`,
		// R15/D108 — a family is one manager and accepted members. Every player
		// has at most one membership, enforced by the unique user_id index.
		`CREATE TABLE IF NOT EXISTS families (
		    id               TEXT PRIMARY KEY,
		    manager_user_id  TEXT NOT NULL UNIQUE REFERENCES users(id),
		    status           TEXT NOT NULL,
		    admin_note       TEXT NOT NULL DEFAULT '',
		    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
		    submitted_at     TIMESTAMPTZ,
		    reviewed_at      TIMESTAMPTZ
		);`,
		`CREATE TABLE IF NOT EXISTS family_members (
		    family_id  TEXT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
		    user_id    TEXT NOT NULL UNIQUE REFERENCES users(id),
		    joined_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
		    active_at  TIMESTAMPTZ,
		    PRIMARY KEY (family_id, user_id)
		);`,
		// Only the hash is stored. A partial unique index guarantees one live
		// link per family; generating another revokes the old one first.
		`CREATE TABLE IF NOT EXISTS family_invites (
		    id          TEXT PRIMARY KEY,
		    family_id   TEXT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
		    token_hash  TEXT NOT NULL UNIQUE,
		    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
		    expires_at  TIMESTAMPTZ NOT NULL,
		    used_at     TIMESTAMPTZ,
		    revoked_at  TIMESTAMPTZ
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_family_invite_live ON family_invites (family_id) WHERE used_at IS NULL AND revoked_at IS NULL;`,
		`CREATE TABLE IF NOT EXISTS parts (
		    id         TEXT PRIMARY KEY,
		    type       TEXT NOT NULL,
		    name       TEXT NOT NULL,
		    enabled    BOOLEAN NOT NULL DEFAULT true,
		    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		    CONSTRAINT uq_part_type_name UNIQUE (type, name)
		);`,
		`CREATE TABLE IF NOT EXISTS beys (
		    id              TEXT PRIMARY KEY,
		    registration_id TEXT NOT NULL REFERENCES registrations(id),
		    blade_id        TEXT NOT NULL REFERENCES parts(id),
		    ratchet_id      TEXT NOT NULL REFERENCES parts(id),
		    bit_id          TEXT NOT NULL REFERENCES parts(id),
		    photo           BYTEA,
		    content_type    TEXT NOT NULL DEFAULT '',
		    source          TEXT NOT NULL,
		    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		// The deck photo is one image per registration covering all of a
		// player's beys (D17/D18) — separate table so the small registration
		// rows (queue scans) never drag megabytes along.
		// D18: beys no longer store a photo. Deployments created before D18
		// have `photo BYTEA NOT NULL`; relax it so parts-only inserts work.
		`ALTER TABLE beys ALTER COLUMN photo DROP NOT NULL;`,
		// Legacy deployments also made `content_type` NOT NULL without a default;
		// give it one so parts-only inserts (which never write it) still work.
		`ALTER TABLE beys ALTER COLUMN content_type SET DEFAULT '';`,
		// D49: the Custom Line adds chip / over blade / assist blade, and a
		// ratchet-integrated blade has no ratchet — so `ratchet_id` is relaxed.
		// On a Basic/Unique bey the three new columns stay empty, which is what
		// every pre-CX row already is.
		`ALTER TABLE beys ADD COLUMN IF NOT EXISTS chip_id TEXT REFERENCES parts(id);`,
		`ALTER TABLE beys ADD COLUMN IF NOT EXISTS over_blade_id TEXT REFERENCES parts(id);`,
		`ALTER TABLE beys ADD COLUMN IF NOT EXISTS assist_blade_id TEXT REFERENCES parts(id);`,
		`ALTER TABLE beys ALTER COLUMN ratchet_id DROP NOT NULL;`,
		`CREATE TABLE IF NOT EXISTS registration_photos (
		    registration_id TEXT PRIMARY KEY REFERENCES registrations(id),
		    photo           BYTEA NOT NULL,
		    content_type    TEXT NOT NULL,
		    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		// Rank Points are per (season, user): a season reset is just a new row
		// key, never an update of the old season (R8/D22).
		`CREATE TABLE IF NOT EXISTS player_ratings (
		    season_id  TEXT NOT NULL REFERENCES seasons(id),
		    user_id    TEXT NOT NULL REFERENCES users(id),
		    rating     DOUBLE PRECISION NOT NULL,
		    games      BIGINT NOT NULL DEFAULT 0,
		    wins       BIGINT NOT NULL DEFAULT 0,
		    losses     BIGINT NOT NULL DEFAULT 0,
		    draws      BIGINT NOT NULL DEFAULT 0,
		    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		    PRIMARY KEY (season_id, user_id)
		);`,
		// One completed rated match. A side's user id is empty for a guest (D34),
		// so the name is always stored alongside.
		`CREATE TABLE IF NOT EXISTS matches (
		    id          TEXT PRIMARY KEY,
		    season_id   TEXT NOT NULL REFERENCES seasons(id),
		    event_id    TEXT NOT NULL DEFAULT '',
		    source      TEXT NOT NULL DEFAULT '',
		    external_id TEXT NOT NULL DEFAULT '',
		    a_user_id   TEXT NOT NULL DEFAULT '',
		    a_name      TEXT NOT NULL DEFAULT '',
		    b_user_id   TEXT NOT NULL DEFAULT '',
		    b_name      TEXT NOT NULL DEFAULT '',
		    a_score     DOUBLE PRECISION NOT NULL,
		    stage       TEXT NOT NULL DEFAULT '',
		    play_order  BIGINT NOT NULL DEFAULT 0,
		    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		// R11.2 — the ±RP each side moved, as the player sees it (the rounded
		// difference), written when the ratings are applied and rewritten by a
		// rebuild (R9.5). NULL for a guest side (D34).
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS a_rp_delta BIGINT;`,
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS b_rp_delta BIGINT;`,
		// R9.1/R10.2 — the bracket's own ordering (Challonge's
		// suggested_play_order), which is the order the rebuild folds an event's
		// matches in, newest first (D57).
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS play_order BIGINT NOT NULL DEFAULT 0;`,
		// R10.2/D57 — which stage the match belongs to ("group" or "bracket").
		// Challonge restarts suggested_play_order at each stage, so stage is
		// what keeps a top cut's early play order from sorting inside the group
		// stage. Empty on rows recorded before stages were stored; a re-sync
		// fills them in.
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS stage TEXT NOT NULL DEFAULT '';`,
		// R9.5/R11.2 — when the bracket recorded the result (Challonge's
		// timestamps.updated_at). Inside a stage it orders the replay and the
		// history by when matches were actually finished; NULL on rows recorded
		// before it was stored, which fall back to play order.
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS played_at TIMESTAMPTZ;`,
		// R8.7/D70 — each side's round total (A 4, B 3), parsed from
		// Challonge's score string. 0/0 means unknown or scoreless; the replay
		// then keeps the full K and the history shows no score. A re-sync
		// backfills both.
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS a_points BIGINT NOT NULL DEFAULT 0;`,
		`ALTER TABLE matches ADD COLUMN IF NOT EXISTS b_points BIGINT NOT NULL DEFAULT 0;`,
		// Idempotent sync: a match reported twice by the same source is one row.
		// Partial, so matches with no external id are never deduplicated.
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_match_source_external
		    ON matches (source, external_id) WHERE external_id <> '';`,
		`CREATE INDEX IF NOT EXISTS ix_matches_season ON matches (season_id);`,
		// R9.7/D77 — small key/value settings table. Today it holds the admin's
		// default season for the public board ("default_season_id"); a missing
		// row means no pin.
		`CREATE TABLE IF NOT EXISTS app_settings (
		    key   TEXT PRIMARY KEY,
		    value TEXT NOT NULL
		);`,
	}
	for _, q := range stmts {
		if _, err := p.pool.Exec(ctx, q); err != nil {
			return fmt.Errorf("ensure schema: %w", err)
		}
	}
	return nil
}

func (p *PostgresStore) CreateUser(ctx context.Context, u domain.User) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO users (id, email, username, password_hash, google_sub, role, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		u.ID, u.Email, u.Username, u.PasswordHash, u.GoogleSub, string(u.Role), u.CreatedAt)
	if isUniqueViolation(err) {
		return whichTaken(ctx, p, u.Email, u.Username)
	}
	return err
}

// bootstrapLockKey serialises the first-admin decision. It is a constant, not a
// hash of anything: every registration on a fresh club takes this one lock, and
// once an admin exists the branch is never taken again.
const bootstrapLockKey int64 = 0x42545A01 // "BTZ\x01"

// CreateUserBootstrapping makes the count-and-insert one step. Without it two
// people registering at the same moment both read "no admins" and both become
// admin — the one rule that hands out superuser.
func (p *PostgresStore) CreateUserBootstrapping(ctx context.Context, u domain.User, adminIfNone bool) (domain.User, error) {
	if !adminIfNone {
		return u, p.CreateUser(ctx, u)
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bootstrapLockKey); err != nil {
		return domain.User{}, err
	}
	var admins int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = $1`, string(domain.RoleAdmin)).Scan(&admins); err != nil {
		return domain.User{}, err
	}
	if admins == 0 {
		u.Role = domain.RoleAdmin
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO users (id, email, username, password_hash, google_sub, role, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		u.ID, u.Email, u.Username, u.PasswordHash, u.GoogleSub, string(u.Role), u.CreatedAt); err != nil {
		if isUniqueViolation(err) {
			return domain.User{}, whichTaken(ctx, p, u.Email, u.Username)
		}
		return domain.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (p *PostgresStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return p.get(ctx, "email = $1", email)
}

func (p *PostgresStore) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return p.get(ctx, "id = $1", id)
}

func (p *PostgresStore) GetUserByUsername(ctx context.Context, username string) (domain.User, error) {
	// D85 — "wafi" and "Wafi" are the same player name.
	return p.get(ctx, "LOWER(username) = LOWER($1)", username)
}

// ListUsers returns every account, oldest first (the bootstrap admin leads).
func (p *PostgresStore) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := p.pool.Query(ctx, `
SELECT id, email, username, password_hash, google_sub, role, created_at, password_reset_requested_at, disabled_at
FROM users ORDER BY created_at, username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		var u domain.User
		var googleSub *string
		if err := rows.Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &googleSub, &u.Role, &u.CreatedAt, &u.PasswordResetRequestedAt, &u.DisabledAt); err != nil {
			return nil, err
		}
		u.GoogleSub = googleSub
		out = append(out, u)
	}
	return out, rows.Err()
}

// CountUserActivity reports each account's rated games and registrations
// (R1.8). Two grouped reads rather than a per-row query: a match counts for
// both sides that are accounts (a guest has no id, D34), and every registration
// counts — including cancelled ones, since the account did register.
func (p *PostgresStore) CountUserActivity(ctx context.Context) (map[string]domain.UserActivity, error) {
	out := map[string]domain.UserActivity{}
	rows, err := p.pool.Query(ctx, `
SELECT side, count(*) FROM (
    SELECT a_user_id AS side FROM matches WHERE a_user_id <> ''
    UNION ALL
    SELECT b_user_id AS side FROM matches WHERE b_user_id <> ''
) t GROUP BY side`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		a := out[id]
		a.Games = n
		out[id] = a
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = p.pool.Query(ctx, `SELECT user_id, count(*) FROM registrations GROUP BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		a := out[id]
		a.Registrations = n
		out[id] = a
	}
	return out, rows.Err()
}

func (p *PostgresStore) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := p.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = $1`, string(domain.RoleAdmin)).Scan(&n)
	return n, err
}

func (p *PostgresStore) UpdateUser(ctx context.Context, u domain.User) error {
	tag, err := p.pool.Exec(ctx, `
UPDATE users SET username = $2, google_sub = $3, role = $4, password_hash = $5, password_reset_requested_at = $6, disabled_at = $7 WHERE id = $1`,
		u.ID, u.Username, u.GoogleSub, string(u.Role), u.PasswordHash, u.PasswordResetRequestedAt, u.DisabledAt)
	if isUniqueViolation(err) {
		// Email is immutable here; the only unique value this statement writes
		// is the username (D86), including the LOWER(username) index.
		return domain.ErrUsernameTaken
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (p *PostgresStore) get(ctx context.Context, where string, arg any) (domain.User, error) {
	row := p.pool.QueryRow(ctx, `
SELECT id, email, username, password_hash, google_sub, role, created_at, password_reset_requested_at, disabled_at
FROM users WHERE `+where, arg)
	return scanUser(row)
}

func scanUser(row pgx.Row) (domain.User, error) {
	var u domain.User
	var googleSub *string
	if err := row.Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &googleSub, &u.Role, &u.CreatedAt, &u.PasswordResetRequestedAt, &u.DisabledAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	u.GoogleSub = googleSub
	return u, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func whichTaken(ctx context.Context, p *PostgresStore, email, username string) error {
	if _, err := p.GetUserByEmail(ctx, email); err == nil {
		return domain.ErrEmailTaken
	}
	return domain.ErrUsernameTaken
}
