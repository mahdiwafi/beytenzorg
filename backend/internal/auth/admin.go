package auth

import (
	"context"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// User administration (R1.6). The bootstrap rule makes exactly one admin out of
// the first account; from then on an existing admin grants the role in-app.

// ListUsers returns every account, oldest first. Callers must be admins — the
// HTTP layer enforces that; this layer has no notion of "who is asking".
func (s *AccountService) ListUsers(ctx context.Context) ([]domain.User, error) {
	return s.st.ListUsers(ctx)
}

// SetRole grants or revokes the admin role (R1.6). It is idempotent, and it
// refuses to remove the last admin: that would lock everyone out of
// administration, and the only way back would be direct database access.
//
// The last-admin check is read-then-write rather than a locking transaction, so
// two admins demoting each other in the same instant could both pass it. At one
// or two admins the race is not worth a serializable transaction; the fix if it
// ever bites is a single conditional UPDATE.
func (s *AccountService) SetRole(ctx context.Context, userID string, role domain.Role) (domain.User, error) {
	if role != domain.RoleAdmin && role != domain.RoleParticipant {
		return domain.User{}, domain.ErrInvalidInput
	}
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if u.Role == role {
		return u, nil
	}
	if role == domain.RoleParticipant {
		n, err := s.st.CountAdmins(ctx)
		if err != nil {
			return domain.User{}, err
		}
		if n <= 1 {
			return domain.User{}, domain.ErrLastAdmin
		}
	}
	u.Role = role
	if err := s.st.UpdateUser(ctx, u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}
