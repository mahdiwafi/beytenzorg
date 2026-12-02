package api

import (
	"errors"
	"net/http"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// R1.7 — password recovery. No email service exists here, so the flow is
// request (participant) → issue a one-time temporary password (admin) →
// change it (participant).

// handlePasswordResetRequest records that an account wants a reset. It always
// answers the same way so it cannot be used to discover who has an account.
func (s *Server) handlePasswordResetRequest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.authSvc.RequestPasswordReset(r.Context(), in.Email); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Request received — an admin can now issue a reset for that account.",
	})
}

// handleIssuePasswordReset (admin) generates a temporary password and returns
// it once, for the admin to hand to the player.
func (s *Server) handleIssuePasswordReset(w http.ResponseWriter, r *http.Request) {
	u, temp, err := s.authSvc.IssuePasswordReset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	// The activity counts ride along so the row the admin is looking at keeps
	// them (R1.8) — the response replaces that row in the list.
	activity, err := s.authSvc.UserActivity(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":     adminUserView(u, activity[u.ID]),
		"password": temp,
		"message":  "Temporary password for " + u.Username + " — give it to them; they sign in and change it.",
	})
}

// handleChangePassword (signed-in) replaces the caller's own password after
// checking the current one.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	err := s.authSvc.ChangePassword(r.Context(), currentUser(r).Subject, in.Current, in.Next)
	switch {
	case errors.Is(err, domain.ErrWrongPassword):
		// R1.11 — the account form names this refusal like every other.
		writeErrorCode(w, http.StatusForbidden, "current password is incorrect", "current_password_wrong")
	case err != nil:
		writeDomainError(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"message": "Password updated ✓"})
	}
}
