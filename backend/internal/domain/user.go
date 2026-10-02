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
	RoleAdmin       Role = "admin"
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
}

// Domain-level sentinel errors. The API layer maps these to HTTP status codes.
var (
	ErrEmailTaken     = errors.New("email already registered")
	ErrUsernameTaken  = errors.New("username already taken")
	ErrNotFound       = errors.New("not found")
	ErrInvalidInput   = errors.New("invalid input")
	ErrWrongPassword  = errors.New("email or password is wrong")
	ErrGoogleMismatch = errors.New("google account could not be verified")

	// R1.6 — user administration.
	ErrLastAdmin = errors.New("cannot remove the last admin")
)
