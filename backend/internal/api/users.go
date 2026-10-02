package api

import (
	"net/http"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// R1.6 — user administration. An existing admin grants or revokes the admin
// role in-app, so the league is never owned by whoever happened to register
// first and never needs database access to hand over the keys.

// handleListUsers returns every account for the admin's user list.
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.authSvc.ListUsers(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, adminUserView(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

// handleSetUserRole promotes or demotes one account. The role lives in the
// token, so a promoted user keeps their current session until they sign in
// again — the response says so rather than leaving it as a surprise.
func (s *Server) handleSetUserRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := s.authSvc.SetRole(r.Context(), r.PathValue("id"), domain.Role(in.Role))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	msg := u.Username + " is an admin now — they may need to sign in again."
	if u.Role == domain.RoleParticipant {
		msg = u.Username + " is a participant now."
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": adminUserView(u), "message": msg})
}

func adminUserView(u domain.User) map[string]any {
	return map[string]any{
		"id":         u.ID,
		"email":      u.Email,
		"username":   u.Username,
		"role":       u.Role,
		"created_at": u.CreatedAt,
		// R1.7 — set when the account asked for a password reset.
		"password_reset_requested": u.PasswordResetRequestedAt != nil,
	}
}
