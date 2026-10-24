package api

import (
	"net/http"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// R1.6 — user administration. An existing admin grants or revokes the admin
// role in-app, so the league is never owned by whoever happened to register
// first and never needs database access to hand over the keys. R1.8 adds the
// other two things the same screen needs: an account's activity, so a spam
// account is findable, and the disable switch itself.

// handleListUsers returns every account for the admin's user list, each with
// its activity counts (R1.8). `?filter=` narrows the list on the server so the
// switchboard's chips are one click: `never_played` (no rated games and no
// registrations — the dummy-account shortlist), `disabled`, `reset_requested`
// (the account is waiting on a temporary password), and the three roles
// `participant`, `staff`, `admin` (D96).
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.authSvc.ListUsers(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	activity, err := s.authSvc.UserActivity(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	filter := r.URL.Query().Get("filter")
	var keep func(domain.User, domain.UserActivity) bool
	switch filter {
	case "":
	case "never_played":
		keep = func(_ domain.User, a domain.UserActivity) bool {
			return a.Games == 0 && a.Registrations == 0
		}
	case "disabled":
		keep = func(u domain.User, _ domain.UserActivity) bool { return u.DisabledAt != nil }
	case "reset_requested":
		keep = func(u domain.User, _ domain.UserActivity) bool {
			return u.PasswordResetRequestedAt != nil
		}
	case "participant", "staff", "admin":
		want := domain.Role(filter)
		keep = func(u domain.User, _ domain.UserActivity) bool { return u.Role == want }
	default:
		writeError(w, http.StatusBadRequest, "unknown filter")
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		act := activity[u.ID]
		if keep != nil && !keep(u, act) {
			continue
		}
		out = append(out, adminUserView(u, act))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

// handlePatchUser applies an admin action to one account: a role change
// (R1.6), a username change (D86) or the disable switch (R1.8). The disable is
// applied last, so locking an admin out and taking their role away in one
// request works in the only order that can succeed.
//
// The role and username live in the token, so a changed user keeps their
// current session's copy until they sign in again — the response says so
// rather than leaving it as a surprise. A disabled user keeps an already-issued
// token until it expires too (the honest limit D60 states); what the switch
// stops at once is signing in and registering.
func (s *Server) handlePatchUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role     *string `json:"role"`
		Username *string `json:"username"`
		Disabled *bool   `json:"disabled"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.Role == nil && in.Username == nil && in.Disabled == nil {
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	id := r.PathValue("id")
	var u domain.User
	var err error
	msg := ""
	if in.Role != nil {
		u, err = s.authSvc.SetRole(r.Context(), id, domain.Role(*in.Role))
		if err != nil {
			writeDomainError(w, err)
			return
		}
		switch u.Role {
		case domain.RoleAdmin:
			msg = u.Username + " is an admin now — they may need to sign in again."
		case domain.RoleStaff:
			msg = u.Username + " is desk staff now — they may need to sign in again."
		default:
			msg = u.Username + " is a participant now."
		}
	}
	if in.Username != nil {
		u, err = s.authSvc.SetUsername(r.Context(), id, *in.Username)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		msg = u.Username + " is the new username — they may need to sign in again."
	}
	if in.Disabled != nil {
		u, err = s.authSvc.SetDisabled(r.Context(), id, *in.Disabled)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		if *in.Disabled {
			msg = u.Username + " is disabled — they cannot sign in or register."
		} else {
			msg = u.Username + " can sign in again."
		}
	}
	activity, err := s.authSvc.UserActivity(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": adminUserView(u, activity[u.ID]), "message": msg})
}

// adminUserView is one row of the admin user list. The activity numbers ride
// along (R1.8) because the never-played shortlist is a filter over them and the
// row shows a real player's games before an admin reaches for the switch.
func adminUserView(u domain.User, act domain.UserActivity) map[string]any {
	return map[string]any{
		"id":         u.ID,
		"email":      u.Email,
		"username":   u.Username,
		"role":       u.Role,
		"created_at": u.CreatedAt,
		// R1.7 — set when the account asked for a password reset.
		"password_reset_requested": u.PasswordResetRequestedAt != nil,
		"games":                    act.Games,
		"registrations":            act.Registrations,
		"disabled":                 u.DisabledAt != nil,
	}
}
