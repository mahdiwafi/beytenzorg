// Package store defines persistence abstractions for the backend.
package store

import (
	"context"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Store is the persistence interface used by domain services.
// PostgresStore implements it in postgres.go; MemoryStore is used for tests
// and local development.
type Store interface {
	// Users (R1)
	CreateUser(ctx context.Context, u domain.User) error
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByUsername(ctx context.Context, username string) (domain.User, error)
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	CountAdmins(ctx context.Context) (int, error)
	ListUsers(ctx context.Context) ([]domain.User, error) // admin user administration (R1.6)
	UpdateUser(ctx context.Context, u domain.User) error

	// Seasons (R2)
	CreateSeason(ctx context.Context, s domain.Season) (domain.Season, error)
	GetSeason(ctx context.Context, id string) (domain.Season, error)
	ListSeasons(ctx context.Context) ([]domain.Season, error)

	// Events (R2)
	CreateEvent(ctx context.Context, e domain.Event) (domain.Event, error)
	GetEvent(ctx context.Context, id string) (domain.Event, error)
	UpdateEvent(ctx context.Context, e domain.Event) error
	ListEvents(ctx context.Context) ([]domain.Event, error) // SeasonName populated

	// Registrations (R3)
	CreateRegistration(ctx context.Context, r domain.Registration) (domain.Registration, error)
	GetRegistrationByID(ctx context.Context, id string) (domain.Registration, error)
	GetRegistrationByEventUser(ctx context.Context, eventID, userID string) (domain.Registration, error)
	// R3.3/R5.5 — the code the participant shows at the desk resolves to their
	// registration, so the admin never has to find them in the queue.
	GetRegistrationByProofCode(ctx context.Context, code string) (domain.Registration, error)
	ListRegistrationsByUser(ctx context.Context, userID string) ([]domain.Registration, error)
	ListRegistrationsByEvent(ctx context.Context, eventID string) ([]domain.Registration, error) // admin queue (R5)
	UpdateRegistration(ctx context.Context, r domain.Registration) error

	// Catalog (R7 seed; R4 part validation)
	CreatePart(ctx context.Context, p domain.BeyPart) error // ErrPartNameTaken when type+name exists
	UpdatePart(ctx context.Context, p domain.BeyPart) error // enable/disable etc.
	GetPart(ctx context.Context, id string) (domain.BeyPart, error)
	ListParts(ctx context.Context) ([]domain.BeyPart, error)

	// Beys (R4/R5) — each bey is a parts-only combination (no photo).
	CreateBey(ctx context.Context, b domain.Bey) (domain.Bey, error)
	GetBey(ctx context.Context, id string) (domain.Bey, error)
	UpdateBey(ctx context.Context, b domain.Bey) error
	DeleteBey(ctx context.Context, id string) error
	ListBeysByRegistration(ctx context.Context, registrationID string) ([]domain.Bey, error)

	// Deck photo (R4/R5) — one photo per registration, covering the whole deck.
	SetRegistrationPhoto(ctx context.Context, registrationID string, photo []byte, contentType string) error
	RegistrationPhoto(ctx context.Context, registrationID string) ([]byte, string, error) // ErrNotFound when absent
	RegistrationHasPhoto(ctx context.Context, registrationID string) (bool, error)

	// Avatar (R11.3) — one image per account, replacing any previous one. It is
	// stored apart from the user row for the same reason the deck photo is
	// stored apart from the registration: scans never drag megabytes along.
	SetUserAvatar(ctx context.Context, userID string, photo []byte, contentType string) error
	UserAvatar(ctx context.Context, userID string) ([]byte, string, error) // ErrNotFound when absent
	HasUserAvatar(ctx context.Context, userID string) (bool, error)        // one player's answer; the board reads them in bulk instead (R9.3)

	// Rank Points & standings (R8/R9), scoped to one season.
	GetPlayerRating(ctx context.Context, seasonID, userID string) (domain.PlayerRating, error)       // ErrNotFound when the player has no rated game yet
	ListSeasonRatings(ctx context.Context, seasonID string) ([]domain.PlayerRating, error)           // Username + HasAvatar populated; the leaderboard pool
	RecordMatch(ctx context.Context, m domain.MatchResult, ratings []domain.PlayerRating) error      // ErrMatchExists; match + both ratings land together or not at all
	GetMatchByExternalID(ctx context.Context, source, externalID string) (domain.MatchResult, error) // ErrNotFound when absent
	ListMatchesBySeason(ctx context.Context, seasonID string) ([]domain.MatchResult, error)
}
