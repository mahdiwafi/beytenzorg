package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// maxUploadBytes bounds a whole multipart submission (1 bey photo ≤5 MB plus
// form overhead). The service itself caps the photo and sniffs its type.
const maxUploadBytes = 10 << 20

// --- catalog ---

func (s *Server) handleListCatalog(w http.ResponseWriter, r *http.Request) {
	parts, err := s.checkSvc.ListCatalog(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := []map[string]any{}
	for _, p := range parts {
		if !p.Enabled {
			continue // only selectable parts are exposed publicly
		}
		out = append(out, map[string]any{
			"id": p.ID, "type": p.Type, "name": p.Name,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"parts": out})
}

func (s *Server) handleCreatePart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	p, err := s.checkSvc.AdminCreatePart(r.Context(), domain.PartType(in.Type), in.Name)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": p.ID, "type": p.Type, "name": p.Name, "enabled": p.Enabled,
	})
}

// --- participant bey submission (R4) ---

func (s *Server) handleSubmitBey(w http.ResponseWriter, r *http.Request) {
	in, ok := readBeyForm(w, r)
	if !ok {
		return
	}
	b, err := s.checkSvc.SubmitBey(r.Context(), currentUser(r).Subject, r.PathValue("id"), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"bey":     participantBeyView(b),
		"message": "bey submitted — an admin will confirm it",
	})
}

func (s *Server) handleMyBeys(w http.ResponseWriter, r *http.Request) {
	beys, err := s.checkSvc.ListOwnBeys(r.Context(), currentUser(r).Subject, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := []map[string]any{}
	for _, b := range beys {
		out = append(out, participantBeyView(b))
	}
	writeJSON(w, http.StatusOK, map[string]any{"beys": out})
}

func (s *Server) handleDeleteBey(w http.ResponseWriter, r *http.Request) {
	if err := s.checkSvc.DeleteOwnBey(r.Context(), currentUser(r).Subject,
		r.PathValue("id"), r.PathValue("beyID")); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "bey removed"})
}

func (s *Server) handleBeyPhoto(w http.ResponseWriter, r *http.Request) {
	photo, ct, err := s.checkSvc.BeyPhoto(r.Context(), currentUser(r).Subject,
		domain.Role(currentUser(r).Role), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(photo)
}

// --- admin queue & actions (R5) ---

func (s *Server) handleEventQueue(w http.ResponseWriter, r *http.Request) {
	items, ev, err := s.checkSvc.EventQueue(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	regs := []map[string]any{}
	for _, it := range items {
		m := map[string]any{
			"id": it.Registration.ID, "user_id": it.Registration.UserID,
			"username": it.Username, "email": it.UserEmail,
			"status": it.Registration.Status, "admin_note": it.Registration.AdminNote,
			"created_at": it.Registration.CreatedAt, "bey_count": it.BeyCount,
			"has_photo": it.HasPhoto,
		}
		if it.Registration.ConfirmedAt != nil {
			m["confirmed_at"] = it.Registration.ConfirmedAt
		}
		regs = append(regs, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event": eventView(ev), "registrations": regs,
	})
}

func (s *Server) handleAdminRegistration(w http.ResponseWriter, r *http.Request) {
	d, err := s.checkSvc.AdminDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registration": adminRegistrationView(d)})
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	if _, err := s.checkSvc.Confirm(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	d, err := s.checkSvc.AdminDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": adminRegistrationView(d),
		"message":      "confirmed — payment marked paid and bey verified",
	})
}

func (s *Server) handleRetake(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if _, err := s.checkSvc.Retake(r.Context(), r.PathValue("id"), in.Note); err != nil {
		writeDomainError(w, err)
		return
	}
	d, err := s.checkSvc.AdminDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": adminRegistrationView(d),
		"message":      "retake requested",
	})
}

func (s *Server) handleCapture(w http.ResponseWriter, r *http.Request) {
	in, ok := readBeyForm(w, r)
	if !ok {
		return
	}
	b, err := s.checkSvc.CaptureBey(r.Context(), r.PathValue("id"), r.FormValue("bey_id"), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"bey":     participantBeyView(b),
		"message": "photo captured by admin",
	})
}

// --- helpers ---

// readBeyForm parses a multipart bey submission (photo + blade/ratchet/bit).
// Validation of the image itself happens in the service (AC-R4.2).
func readBeyForm(w http.ResponseWriter, r *http.Request) (checkin.BeyInput, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart form with photo + parts")
		return checkin.BeyInput{}, false
	}
	in := checkin.BeyInput{
		BladeID:   strings.TrimSpace(r.FormValue("blade_id")),
		RatchetID: strings.TrimSpace(r.FormValue("ratchet_id")),
		BitID:     strings.TrimSpace(r.FormValue("bit_id")),
	}
	f, _, err := r.FormFile("photo")
	if err == nil {
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil {
			writeError(w, http.StatusBadRequest, "could not read photo")
			return checkin.BeyInput{}, false
		}
		in.Photo = data
	}
	return in, true
}

func participantBeyView(b domain.Bey) map[string]any {
	return map[string]any{
		"id":           b.ID,
		"blade_id":     b.BladeID,
		"ratchet_id":   b.RatchetID,
		"bit_id":       b.BitID,
		"source":       b.Source,
		"content_type": b.ContentType,
		"created_at":   b.CreatedAt,
		"photo_url":    "/api/beys/" + b.ID + "/photo",
	}
}

func adminRegistrationView(d checkin.AdminDetailView) map[string]any {
	m := map[string]any{
		"id":         d.Registration.ID,
		"event_id":   d.Registration.EventID,
		"user_id":    d.Registration.UserID,
		"username":   d.Username,
		"email":      d.UserEmail,
		"status":     d.Registration.Status,
		"admin_note": d.Registration.AdminNote,
		"created_at": d.Registration.CreatedAt,
		"event":      eventView(d.Event),
		"beys":       beyMetaViews(d.Beys),
	}
	// The admin manages the proof code; it is only ever exposed over HTTPS to
	// authorized sessions and still hidden from the participant until confirmed.
	m["proof_code"] = d.Registration.ProofCode
	if d.Registration.ConfirmedAt != nil {
		m["confirmed_at"] = d.Registration.ConfirmedAt
	}
	return m
}

func beyMetaViews(beys []checkin.BeyMeta) []map[string]any {
	out := []map[string]any{}
	for _, b := range beys {
		out = append(out, map[string]any{
			"id":           b.ID,
			"blade_id":     b.BladeID,
			"blade_name":   b.BladeName,
			"ratchet_id":   b.RatchetID,
			"ratchet_name": b.RatchetName,
			"bit_id":       b.BitID,
			"bit_name":     b.BitName,
			"source":       b.Source,
			"content_type": b.ContentType,
			"created_at":   b.CreatedAt,
			"photo_url":    "/api/beys/" + b.ID + "/photo",
		})
	}
	return out
}
