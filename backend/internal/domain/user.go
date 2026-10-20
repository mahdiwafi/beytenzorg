// Package domain holds core entities shared across the backend.
package domain

import (
	"errors"
	"time"
)

// Role describes what a user is allowed to do.
type Role string

const (
	RoleParticipant Role = "participant"
	// RoleStaff is the desk: registration, check-in and bracket entry only.
	// It cannot manage seasons, events, accounts, the catalog or ratings.
	RoleStaff Role = "staff"
	// RoleAdmin is the superadmin: everything the app can do.
	RoleAdmin Role = "admin"
)

// User is an account in the system.
type User struct {
	ID           string
	Email        string
	Username     string
	PasswordHash string
	GoogleSub    *string // set when the account was created via / linked to Google
	Role         Role
	CreatedAt    time.Time
	// PasswordResetRequestedAt is set when the account asks for a reset (R1.7)
	// and cleared once an admin issues one. There is no email service, so this
	// is the only notification channel: the request shows up in the admin list.
	PasswordResetRequestedAt *time.Time
	// DisabledAt is set when an admin disables the account (R1.8/D60). A
	// disabled account cannot sign in or register for an event, but nothing it
	// did is removed: its registrations and match history stay exactly as they
	// were, because deleting them would break the Challonge participant link
	// (R6) and the leaderboard's past. Disabling is reversible.
	DisabledAt *time.Time
}

// UserActivity is what the admin user list reports per account (R1.8/D60): the
// two numbers that separate a real player from a spam account. An account with
// no rated games and no registrations is the never-played shortlist.
type UserActivity struct {
	Games         int // rated matches the account appears on either side of
	Registrations int // event registrations, cancelled ones included
}

// Domain-level sentinel errors. The API layer maps these to HTTP status codes.
var (
	ErrEmailTaken    = errors.New("email already registered")
	ErrUsernameTaken = errors.New("username already taken")
	ErrNotFound      = errors.New("not found")
	ErrInvalidInput  = errors.New("invalid input")
	// Registration rules are named separately so the player is told what to
	// fix instead of a bare "invalid input".
	ErrInvalidEmail    = errors.New("enter a valid email address")
	ErrInvalidUsername = errors.New("username must be 3–20 characters: letters, numbers, spaces, dots, dashes, apostrophes or underscores, starting and ending with a letter, number or underscore")
	ErrWeakPassword    = errors.New("password must be at least 8 characters")
	ErrWrongPassword   = errors.New("email or password is wrong")
	ErrGoogleMismatch  = errors.New("google account could not be verified")

	// R1.6 — user administration.
	ErrLastAdmin = errors.New("cannot remove the last admin")
	// R1.8 — the account was disabled by an admin: sign-in and re-registration
	// are refused, though an already-issued token keeps working until it expires
	// (the honest limit D60 states).
	ErrAccountDisabled = errors.New("this account is disabled")
)
