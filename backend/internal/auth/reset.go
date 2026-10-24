package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// R1.7 — password recovery. There is no email service in this stack, so a reset
// cannot be a self-service link. Instead: the account *asks*, and an admin
// *issues* a one-time temporary password that the player signs in with and
// changes. The request flag is the whole notification channel — it shows up in
// the admin user list.

// tempChars omits visually ambiguous characters (0/O, 1/I/l) so a temp password
// can be read off a screen and typed by hand.
const tempChars = "ABCDEFGHJKMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"

func newTempPassword() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = tempChars[int(c)%len(tempChars)]
	}
	return string(out)
}

// RequestPasswordReset flags an account as wanting a reset. It never reports
// whether the email exists (no account enumeration) and is safe to call for an
// unknown address.
func (s *AccountService) RequestPasswordReset(ctx context.Context, email string) error {
	u, err := s.st.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	u.PasswordResetRequestedAt = &now
	return s.st.UpdateUser(ctx, u)
}

// IssuePasswordReset (admin) sets a fresh temporary password, clears the request
// flag, and returns the plaintext once so the admin can hand it over. It is the
// only time the password is ever readable.
func (s *AccountService) IssuePasswordReset(ctx context.Context, userID string) (domain.User, string, error) {
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return domain.User{}, "", err
	}
	temp := newTempPassword()
	hash, err := hashPassword(temp)
	if err != nil {
		return domain.User{}, "", err
	}
	u.PasswordHash = hash
	u.PasswordResetRequestedAt = nil
	if err := s.st.UpdateUser(ctx, u); err != nil {
		return domain.User{}, "", err
	}
	return u, temp, nil
}

// ChangePassword updates the caller's own password after checking the current
// one. A player reset by an admin uses this to replace the temp password.
func (s *AccountService) ChangePassword(ctx context.Context, userID, current, next string) error {
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash == "" || !verifyPassword(u.PasswordHash, current) {
		return domain.ErrWrongPassword
	}
	if len(next) < s.cfg.MinPasswordLen || len(next) > maxPasswordBytes {
		return domain.ErrWeakPassword
	}
	if strings.TrimSpace(next) == "" {
		return domain.ErrWeakPassword
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	u.PasswordHash = hash
	// D98 — choosing their own password also answers the request; no admin
	// action is needed after this.
	u.PasswordResetRequestedAt = nil
	return s.st.UpdateUser(ctx, u)
}
