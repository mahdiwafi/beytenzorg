// Package store defines persistence abstractions for the backend.
package store

import (
	"context"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Store is the persistence interface used by domain services.
// PostgresStore will implement this in a later phase; MemoryStore is used for
// tests and local development.
type Store interface {
	CreateUser(ctx context.Context, u domain.User) error
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByUsername(ctx context.Context, username string) (domain.User, error)
	CountAdmins(ctx context.Context) (int, error)
	// UpdateUser persists changes to an existing user (e.g. linking a Google sub).
	UpdateUser(ctx context.Context, u domain.User) error
}
