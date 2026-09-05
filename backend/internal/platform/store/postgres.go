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
		    challonge_url           TEXT,
		    challonge_tournament_id TEXT NOT NULL DEFAULT '',
		    created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
		);`,
		// Existing deployments created the table before deck_size existed.
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS deck_size BIGINT NOT NULL DEFAULT 1;`,
		// R6 stores the two-stage bracket's Challonge id on the event.
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS challonge_tournament_id TEXT NOT NULL DEFAULT '';`,
		`CREATE TABLE IF NOT EXISTS registrations (
		    id                      TEXT PRIMARY KEY,
		    event_id                TEXT NOT NULL REFERENCES events(id),
		    user_id                 TEXT NOT NULL REFERENCES users(id),
		    status                  TEXT NOT NULL,
		    proof_code              TEXT NOT NULL,
		    admin_note              TEXT NOT NULL DEFAULT '',
		    challonge_participant_id TEXT NOT NULL DEFAULT '',
		    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
		    confirmed_at            TIMESTAMPTZ,
		    CONSTRAINT uq_reg_event_user UNIQUE (event_id, user_id),
		    CONSTRAINT uq_reg_proof    UNIQUE (proof_code)
		);`,
		// R6 stores the Challonge participant id on the registration.
		`ALTER TABLE registrations ADD COLUMN IF NOT EXISTS challonge_participant_id TEXT NOT NULL DEFAULT '';`,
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
		`CREATE TABLE IF NOT EXISTS registration_photos (
		    registration_id TEXT PRIMARY KEY REFERENCES registrations(id),
		    photo           BYTEA NOT NULL,
		    content_type    TEXT NOT NULL,
		    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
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

func (p *PostgresStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return p.get(ctx, "email = $1", email)
}

func (p *PostgresStore) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return p.get(ctx, "id = $1", id)
}

func (p *PostgresStore) GetUserByUsername(ctx context.Context, username string) (domain.User, error) {
	return p.get(ctx, "username = $1", username)
}

func (p *PostgresStore) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := p.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = $1`, string(domain.RoleAdmin)).Scan(&n)
	return n, err
}

func (p *PostgresStore) UpdateUser(ctx context.Context, u domain.User) error {
	tag, err := p.pool.Exec(ctx, `
UPDATE users SET google_sub = $2, role = $3, password_hash = $4 WHERE id = $1`,
		u.ID, u.GoogleSub, string(u.Role), u.PasswordHash)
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
SELECT id, email, username, password_hash, google_sub, role, created_at
FROM users WHERE `+where, arg)
	return scanUser(row)
}

func scanUser(row pgx.Row) (domain.User, error) {
	var u domain.User
	var googleSub *string
	if err := row.Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &googleSub, &u.Role, &u.CreatedAt); err != nil {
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
