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
	CountAdmins(ctx context.Context) (int, error)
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
	ListRegistrationsByUser(ctx context.Context, userID string) ([]domain.Registration, error)
	UpdateRegistration(ctx context.Context, r domain.Registration) error
}
