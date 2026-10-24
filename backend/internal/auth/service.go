// Package auth implements account registration/login per SPEC R1.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// Role constants are re-exported for callers.
const (
	RoleParticipant domain.Role = domain.RoleParticipant
	RoleStaff       domain.Role = domain.RoleStaff
	RoleAdmin       domain.Role = domain.RoleAdmin
)

// Config tunes account behaviour.
type Config struct {
	BootstrapAdmin bool // if true, first account created in an empty system becomes admin (AC-R1.5)
	MinPasswordLen int
}

// maxPasswordBytes is bcrypt's input limit. Anything longer is rejected as a
// weak password instead of surfacing bcrypt's "password too long" error as a
// 500 — the request is bad, not the server.
const maxPasswordBytes = 72

// RegisterInput is what a participant provides to create an email/password account.
type RegisterInput struct {
	Email    string
	Password string
	Username string
}

// AccountService contains the use-cases of SPEC R1.
type AccountService struct {
	st     store.Store
	tokens TokenIssuer
	google googleVerifier
	cfg    Config
}

// NewAccountService wires an AccountService with its dependencies.
func NewAccountService(st store.Store, tokens TokenIssuer, google googleVerifier, cfg Config) *AccountService {
	if cfg.MinPasswordLen == 0 {
		cfg.MinPasswordLen = 8
	}
	if google == nil {
		google = noopGoogle{}
	}
	return &AccountService{st: st, tokens: tokens, google: google, cfg: cfg}
}

// D85 — a username is a public display name: letters, numbers, spaces, dots,
// dashes, apostrophes and underscores. Whitespace is collapsed before this
// check, and the first/last character must be a letter, number or underscore,
// so a name can never wear accidental whitespace or end in punctuation.
var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_](?:[A-Za-z0-9 _.'-]{1,18}[A-Za-z0-9_])?$`)

// Register creates an account from email+password+username (AC-R1.1).
// The first account in an empty system is promoted to admin (AC-R1.5).
func (s *AccountService) Register(ctx context.Context, in RegisterInput) (domain.User, string, error) {
	in.Email = normalizeEmail(in.Email)
	in.Username = normalizeUsername(in.Username)

	if !strings.Contains(in.Email, "@") {
		return domain.User{}, "", domain.ErrInvalidEmail
	}
	if len(in.Password) < s.cfg.MinPasswordLen || len(in.Password) > maxPasswordBytes {
		return domain.User{}, "", domain.ErrWeakPassword
	}
	if _, err := validUsername(in.Username); err != nil {
		return domain.User{}, "", err
	}
	if _, err := s.st.GetUserByEmail(ctx, in.Email); err == nil {
		return domain.User{}, "", domain.ErrEmailTaken
	}
	if _, err := s.st.GetUserByUsername(ctx, in.Username); err == nil {
		return domain.User{}, "", domain.ErrUsernameTaken
	}

	hash, err := hashPassword(in.Password)
	if err != nil {
		return domain.User{}, "", err
	}

	role := domain.RoleParticipant
	if s.cfg.BootstrapAdmin {
		n, err := s.st.CountAdmins(ctx)
		if err != nil {
			return domain.User{}, "", err
		}
		if n == 0 {
			role = domain.RoleAdmin
		}
	}

	u := domain.User{
		ID: newID(), Email: in.Email, Username: in.Username,
		PasswordHash: hash, Role: role, CreatedAt: time.Now().UTC(),
	}
	if err := s.st.CreateUser(ctx, u); err != nil {
		return domain.User{}, "", err
	}
	tok, err := s.tokens.Issue(u.ID, u.Email, u.Username, u.Role)
	return u, tok, err
}

// LoginWithPassword verifies email+password and returns a session.
func (s *AccountService) LoginWithPassword(ctx context.Context, email, password string) (domain.User, string, error) {
	u, err := s.st.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", domain.ErrWrongPassword
	}
	if err != nil {
		return domain.User{}, "", err
	}
	if u.PasswordHash == "" || !verifyPassword(u.PasswordHash, password) {
		return domain.User{}, "", domain.ErrWrongPassword
	}
	// R1.8 — a disabled account cannot sign in. The check is after the password
	// so a wrong password is still just "wrong password", never a hint that the
	// account exists and is disabled.
	if u.DisabledAt != nil {
		return domain.User{}, "", domain.ErrAccountDisabled
	}
	// D98 — the request flag is a call for help, not a permanent note. A
	// successful password sign-in proves the account is not locked out, so a
	// pending "wants reset" clears itself here (e.g. they remembered the old
	// password). The update is part of the sign-in, so a failed write is
	// reported rather than leaving the admin's queue stale.
	if u.PasswordResetRequestedAt != nil {
		u.PasswordResetRequestedAt = nil
		if err := s.st.UpdateUser(ctx, u); err != nil {
			return domain.User{}, "", err
		}
	}
	tok, err := s.tokens.Issue(u.ID, u.Email, u.Username, u.Role)
	return u, tok, err
}

// LoginWithGoogle exchanges an OAuth code for an account, creating or linking
// it, and returns a session (AC-R1.2).
func (s *AccountService) LoginWithGoogle(ctx context.Context, code string) (domain.User, string, error) {
	profile, err := s.google.Verify(ctx, code)
	if err != nil {
		return domain.User{}, "", domain.ErrGoogleMismatch
	}
	email := normalizeEmail(profile.Email)

	existing, err := s.st.GetUserByEmail(ctx, email)
	switch {
	case err == nil:
		// R1.8 — Google is a second door into the same account, so it has to be
		// locked too: disabling an account would mean nothing if the owner could
		// walk back in through OAuth.
		if existing.DisabledAt != nil {
			return domain.User{}, "", domain.ErrAccountDisabled
		}
		if existing.GoogleSub == nil {
			existing.GoogleSub = &profile.Sub
			if err := s.st.UpdateUser(ctx, existing); err != nil {
				return domain.User{}, "", err
			}
		}
		tok, err := s.tokens.Issue(existing.ID, existing.Email, existing.Username, existing.Role)
		return existing, tok, err
	case errors.Is(err, domain.ErrNotFound):
		// fall through to create
	default:
		return domain.User{}, "", err
	}

	role := domain.RoleParticipant
	if s.cfg.BootstrapAdmin {
		n, err := s.st.CountAdmins(ctx)
		if err != nil {
			return domain.User{}, "", err
		}
		if n == 0 {
			role = domain.RoleAdmin
		}
	}

	username, err := s.uniqueUsername(ctx, usernameFromEmail(email))
	if err != nil {
		return domain.User{}, "", err
	}
	sub := profile.Sub
	u := domain.User{
		ID: newID(), Email: email, Username: username,
		GoogleSub: &sub, Role: role, CreatedAt: time.Now().UTC(),
	}
	if err := s.st.CreateUser(ctx, u); err != nil {
		return domain.User{}, "", err
	}
	tok, err := s.tokens.Issue(u.ID, u.Email, u.Username, u.Role)
	return u, tok, err
}

func (s *AccountService) uniqueUsername(ctx context.Context, base string) (string, error) {
	if _, err := s.st.GetUserByUsername(ctx, base); errors.Is(err, domain.ErrNotFound) {
		return base, nil
	}
	for i := 2; i < 1000; i++ {
		candidate := base + fmtInt(i)
		if _, err := s.st.GetUserByUsername(ctx, candidate); errors.Is(err, domain.ErrNotFound) {
			return candidate, nil
		}
	}
	return "", domain.ErrInvalidInput
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// normalizeUsername trims the name and collapses any run of whitespace to one
// plain space, so "  Wafi   Bey " and "Wafi Bey" are the same display name
// (D85). Case is preserved for display; uniqueness is case-insensitive in the
// store.
func normalizeUsername(username string) string {
	return strings.Join(strings.Fields(username), " ")
}

// validUsername normalizes a username and enforces the D85 shape. It returns
// the normalized name, which is what callers must store.
func validUsername(username string) (string, error) {
	username = normalizeUsername(username)
	if n := utf8.RuneCountInString(username); n < 3 || n > 20 || !usernameRe.MatchString(username) {
		return "", domain.ErrInvalidUsername
	}
	return username, nil
}

func usernameFromEmail(email string) string {
	at := strings.Index(email, "@")
	if at < 0 {
		return "user"
	}
	base := email[:at]
	base = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			return r
		default:
			return '_'
		}
	}, base)
	if len(base) == 0 {
		return "user"
	}
	if len(base) > 20 {
		base = base[:20]
	}
	return base
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func fmtInt(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return fmtInt(n/10) + string(rune('0'+n%10))
}
