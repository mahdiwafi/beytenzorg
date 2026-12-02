package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/family"
	"github.com/mahdiwafi/beytenzorg/backend/internal/registration"
)

// --- family views ---

func familyView(v family.View) map[string]any {
	out := map[string]any{
		"id":                v.Family.ID,
		"status":            v.Family.Status,
		"name":              v.Name,
		"leader_username":   v.LeaderUsername,
		"is_manager":        v.IsManager,
		"members":           v.Members,
		"pending_count":     v.PendingCount,
		"active_count":      v.ActiveCount,
		"can_invite":        v.CanInvite,
		"can_submit":        v.CanSubmit,
		"can_submit_update": v.CanSubmitUpdate,
		"can_cancel":        v.CanCancel,
		"admin_note":        v.Family.AdminNote,
		"created_at":        v.Family.CreatedAt,
		"submitted_at":      v.Family.SubmittedAt,
		"reviewed_at":       v.Family.ReviewedAt,
	}
	if v.InviteExpiresAt != nil {
		out["invite_expires_at"] = v.InviteExpiresAt
	}
	return out
}

func (s *Server) handleFamily(w http.ResponseWriter, r *http.Request) {
	v, err := s.familySvc.Current(r.Context(), currentUser(r).Subject)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"family": nil})
		return
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": familyView(v)})
}

func (s *Server) handleCreateFamily(w http.ResponseWriter, r *http.Request) {
	v, err := s.familySvc.Create(r.Context(), currentUser(r).Subject)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"family": familyView(v)})
}

func (s *Server) handleDisbandFamily(w http.ResponseWriter, r *http.Request) {
	if err := s.familySvc.Disband(r.Context(), currentUser(r).Subject); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Family cancelled. Every member is free to join another family."})
}

func (s *Server) handleLeaveFamily(w http.ResponseWriter, r *http.Request) {
	disbanded, err := s.familySvc.Leave(r.Context(), currentUser(r).Subject)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	message := "You left the family."
	if disbanded {
		message = "You left the family. It was disbanded and every member is free to join another family."
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": nil, "disbanded": disbanded, "message": message})
}

func (s *Server) handleRemoveFamilyMember(w http.ResponseWriter, r *http.Request) {
	v, err := s.familySvc.RemoveMember(r.Context(), currentUser(r).Subject, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"family": familyView(v), "message": "Member removed. Their manager powers ended immediately.",
	})
}

func (s *Server) handleCreateFamilyInvite(w http.ResponseWriter, r *http.Request) {
	raw, expires, err := s.familySvc.GenerateInvite(r.Context(), currentUser(r).Subject)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": map[string]any{
		"token": raw, "path": "/family/join/" + raw, "expires_at": expires,
	}})
}

func (s *Server) handleFamilyInvitePreview(w http.ResponseWriter, r *http.Request) {
	p, err := s.familySvc.PreviewInvite(r.Context(), r.PathValue("token"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"family_name": p.FamilyName, "leader_username": p.LeaderUsername,
		"expires_at": p.ExpiresAt,
	})
}

func (s *Server) handleAcceptFamilyInvite(w http.ResponseWriter, r *http.Request) {
	v, err := s.familySvc.AcceptInvite(r.Context(), currentUser(r).Subject, r.PathValue("token"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"family":  familyView(v),
		"message": "You're in the family. The family manager still needs to submit it for admin review.",
	})
}

func (s *Server) handleSubmitFamily(w http.ResponseWriter, r *http.Request) {
	v, err := s.familySvc.Submit(r.Context(), currentUser(r).Subject)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"family": familyView(v), "message": "Family submitted for admin review.",
	})
}

func (s *Server) handleSubmitFamilyUpdate(w http.ResponseWriter, r *http.Request) {
	v, err := s.familySvc.SubmitUpdate(r.Context(), currentUser(r).Subject)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"family": familyView(v), "message": "Family update submitted for admin review.",
	})
}

// handleFamilyRegistrations is the manager's read side: active members and
// their live registrations. The manager's own rows are included; the client
// filters the leader out of the Family card because their normal card is shown
// below it.
func (s *Server) handleFamilyRegistrations(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r).Subject
	v, err := s.familySvc.Current(r.Context(), actor)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if !v.IsManager {
		writeErrorCode(w, http.StatusForbidden, "only the family manager can list family registrations", "family_manager_only")
		return
	}
	views := []registration.View{}
	for _, m := range v.Members {
		if !m.Active {
			continue
		}
		memberViews, err := s.regSvc.ListForUser(r.Context(), m.UserID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		views = append(views, memberViews...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": familyView(v), "registrations": registrationRowsFor(views)})
}

func (s *Server) handleCancelRegistration(w http.ResponseWriter, r *http.Request) {
	v, err := s.regSvc.Cancel(r.Context(), currentUser(r).Subject, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": registrationView(v), "message": "Registration cancelled.",
	})
}

// --- admin family review ---

func (s *Server) handleAdminFamilies(w http.ResponseWriter, r *http.Request) {
	views, err := s.familySvc.ListReview(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(views))
	for _, v := range views {
		out = append(out, familyView(v))
	}
	writeJSON(w, http.StatusOK, map[string]any{"families": out})
}

func (s *Server) handleApproveFamily(w http.ResponseWriter, r *http.Request) {
	note, err := readOptionalNote(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	v, err := s.familySvc.Approve(r.Context(), r.PathValue("id"), note)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": familyView(v), "message": "Family approved."})
}

func (s *Server) handleRejectFamily(w http.ResponseWriter, r *http.Request) {
	note, err := readOptionalNote(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(note) == "" {
		writeErrorCode(w, http.StatusUnprocessableEntity, "add a note explaining the rejection", "note_required")
		return
	}
	v, err := s.familySvc.Reject(r.Context(), r.PathValue("id"), note)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": familyView(v), "message": "Family rejected."})
}

func readOptionalNote(w http.ResponseWriter, r *http.Request) (string, error) {
	var in struct {
		Note string `json:"note"`
	}
	if r.Body == nil {
		return "", nil
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(in.Note), nil
}

// registrationRowsFor is kept close to the family handler so a future caller
// cannot accidentally return a member's row without its owner labels.
func registrationRowsFor(views []registration.View) []map[string]any {
	out := make([]map[string]any, 0, len(views))
	for _, v := range views {
		out = append(out, registrationView(v))
	}
	return out
}
