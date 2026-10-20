package auth

import (
	"context"
	"errors"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// User administration (R1.6). The bootstrap rule makes exactly one admin out of
// the first account; from then on an existing admin grants the role in-app.

// ListUsers returns every account, oldest first. Callers must be admins — the
// HTTP layer enforces that; this layer has no notion of "who is asking".
func (s *AccountService) ListUsers(ctx context.Context) ([]domain.User, error) {
	return s.st.ListUsers(ctx)
}

// UserActivity reports each account's rated games and registrations (R1.8) —
// the numbers behind the admin list's activity column and its never-played
// filter. One read for the whole list, not a query per row.
func (s *AccountService) UserActivity(ctx context.Context) (map[string]domain.UserActivity, error) {
	return s.st.CountUserActivity(ctx)
}

// SetRole grants or revokes the admin role and can make an account desk staff
// (R1.6/D87). It is idempotent, and it refuses to remove the last admin: that
// would lock everyone out of administration, and the only way back would be
// direct database access.
//
// The last-admin check is read-then-write rather than a locking transaction, so
// two admins demoting each other in the same instant could both pass it. At one
// or two admins the race is not worth a serializable transaction; the fix if it
// ever bites is a single conditional UPDATE.
func (s *AccountService) SetRole(ctx context.Context, userID string, role domain.Role) (domain.User, error) {
	switch role {
	case domain.RoleAdmin, domain.RoleStaff, domain.RoleParticipant:
	default:
		return domain.User{}, domain.ErrInvalidInput
	}
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if u.Role == role {
		return u, nil
	}
	// Demoting an admin — to participant or to desk — must leave at least one
	// admin behind (D87).
	if u.Role == domain.RoleAdmin && role != domain.RoleAdmin {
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

// SetUsername renames an account (D86). The display case is kept, but the
// normalized name must be free under the same case-insensitive rule as
// registration (D85); renaming only the case of one's own name is allowed.
// The username lives in the session token, so the renamed player keeps seeing
// the old name until they sign in again.
func (s *AccountService) SetUsername(ctx context.Context, userID, username string) (domain.User, error) {
	username, err := validUsername(username)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	other, err := s.st.GetUserByUsername(ctx, username)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, err
	}
	if err == nil && other.ID != userID {
		return domain.User{}, domain.ErrUsernameTaken
	}
	if u.Username == username {
		return u, nil
	}
	u.Username = username
	if err := s.st.UpdateUser(ctx, u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// SetDisabled turns an admin's switch on (disable) or off (re-enable) for one
// account (R1.8/D60). A disabled account cannot sign in or register for an
// event, but nothing it did is removed: its registrations and matches stay
// exactly as they are, because deleting them would break the Challonge
// participant link (R6) and erase history the leaderboard already reflects.
//
// Disabling the last enabled admin is refused for the same reason demotion is
// (R1.6): it would lock everyone out of administration with no way back but
// direct database access. Enabling is never refused.
func (s *AccountService) SetDisabled(ctx context.Context, userID string, disabled bool) (domain.User, error) {
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if disabled == (u.DisabledAt != nil) {
		return u, nil // already in the requested state — idempotent
	}
	if disabled && u.Role == domain.RoleAdmin {
		users, err := s.st.ListUsers(ctx)
		if err != nil {
			return domain.User{}, err
		}
		enabled := 0
		for _, x := range users {
			if x.Role == domain.RoleAdmin && x.DisabledAt == nil {
				enabled++
			}
		}
		if enabled <= 1 {
			return domain.User{}, domain.ErrLastAdmin
		}
	}
	if disabled {
		now := time.Now().UTC()
		u.DisabledAt = &now
	} else {
		u.DisabledAt = nil
	}
	if err := s.st.UpdateUser(ctx, u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}
