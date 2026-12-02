package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// maxUploadBytes bounds a whole multipart submission (1 deck photo <=5 MB plus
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

// --- participant bey parts + deck photo (R4, D18) ---

func (s *Server) handleSubmitBey(w http.ResponseWriter, r *http.Request) {
	in, ok := readBeyJSON(w, r)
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
		"message": "bey recorded — finish your deck, then upload one deck photo",
	})
}

func (s *Server) handleMyBeys(w http.ResponseWriter, r *http.Request) {
	regID := r.PathValue("id")
	beys, err := s.checkSvc.ListOwnBeys(r.Context(), currentUser(r).Subject, regID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	hasDeckPhoto, err := s.checkSvc.OwnDeckPhotoStatus(r.Context(), currentUser(r).Subject, regID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := []map[string]any{}
	for _, b := range beys {
		out = append(out, participantBeyView(b))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"beys":           out,
		"has_deck_photo": hasDeckPhoto,
		"deck_photo_url": deckPhotoURL(regID),
	})
}

func (s *Server) handleDeleteBey(w http.ResponseWriter, r *http.Request) {
	if err := s.checkSvc.DeleteOwnBey(r.Context(), currentUser(r).Subject,
		r.PathValue("id"), r.PathValue("beyID")); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "bey removed"})
}

func (s *Server) handleUploadDeckPhoto(w http.ResponseWriter, r *http.Request) {
	photo, ok := readPhotoFile(w, r)
	if !ok {
		return
	}
	regID := r.PathValue("id")
	if err := s.checkSvc.UploadDeckPhoto(r.Context(), currentUser(r).Subject, regID, photo); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        "deck photo uploaded",
		"has_deck_photo": true,
		"deck_photo_url": deckPhotoURL(regID),
	})
}

// handleDeckPhoto serves the deck photo to its owner or any admin. Everyone
// else gets not-found (no leak of registration existence).
func (s *Server) handleDeckPhoto(w http.ResponseWriter, r *http.Request) {
	photo, ct, err := s.checkSvc.DeckPhoto(r.Context(), currentUser(r).Subject,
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
	// R5.6/D103/D107 — the queue filters match the desk's five working sets:
	// `late` (the desk's own late mark), `self_late` (players who marked
	// themselves and still need a verification press), `at_desk` (players who
	// pressed I'm at the desk and await a press), `accepted` (confirmed or in
	// the bracket), and `pending` (registered but not yet handled). With no
	// filter the late players are listed first, so those chase lists are also
	// the top of the full one.
	filter, err := checkin.ParseQueueFilter(r.URL.Query().Get("filter"))
	if err != nil {
		writeError(w, http.StatusBadRequest, `filter must be "late", "self_late", "at_desk", "accepted", or "pending"`)
		return
	}
	// D105 — `?q=` searches the selected set (or the whole event when no filter
	// is chosen) by username or proof code. Trimming here means a query of
	// spaces behaves like no query.
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	items, ev, err := s.checkSvc.EventQueue(r.Context(), r.PathValue("id"), filter, query)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	regs := []map[string]any{}
	for _, it := range items {
		m := map[string]any{
			"id": it.Registration.ID, "user_id": it.Registration.UserID,
			"username": it.Username,
			"status":   it.Registration.Status, "admin_note": it.Registration.AdminNote,
			"created_at": it.Registration.CreatedAt, "bey_count": it.BeyCount,
			"has_photo": it.HasPhoto, "mark": it.Registration.CheckinMark,
			"arriving_late": it.Registration.CheckinMark.ArrivingLate(),
			// D100 — self-marked and still pre-desk: this row still needs the
			// desk's verification press, unlike a desk late mark.
			"self_late": it.Registration.SelfLate(),
			// D107 — the player's own arrival signal, and whether they are
			// still in the at-desk working set (not yet Verified).
			"at_desk":       it.Registration.AtDesk(),
			"awaiting_desk": it.Registration.AwaitingDesk(),
			// D102 — a late-marked player is verified but has not paid yet.
			"paid": it.Registration.PaymentSettled(),
		}
		if it.Registration.AtDeskAt != nil {
			m["at_desk_at"] = it.Registration.AtDeskAt
		}
		// D91 — the desk works a player, not an account. Email is account data
		// and stays on the superadmin switchboard; a staff token never sees it.
		if isAdminRequest(r) {
			m["email"] = it.UserEmail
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
	writeJSON(w, http.StatusOK, map[string]any{"registration": adminRegistrationView(d, isAdminRequest(r))})
}

// R5.5 — resolve the proof code from the QR the admin scanned (or typed) into
// the same registration view the review queue uses.
func (s *Server) handleRegistrationByProof(w http.ResponseWriter, r *http.Request) {
	d, err := s.checkSvc.AdminDetailByProof(r.Context(), r.PathValue("code"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registration": adminRegistrationView(d, isAdminRequest(r))})
}

// handleConfirm is the desk action (R5.2, D55): one press records the
// verification with its mark and puts the player in the event's bracket
// (R6.1). Only Verified settles the fee; Arriving Late leaves it due when the
// player reaches the desk (D102). The two halves fail independently, and
// neither undoes the other:
//   - no bracket linked yet -> the player is verified and confirmed, and the
//     event-card sync adds them once a bracket is linked (AC-R6.2);
//   - Challonge erroring -> 502 with a message that says the player *is*
//     verified, and the registration stays confirmed and retryable (AC-R6.3).
func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	mark, ok := readCheckinMark(w, r)
	if !ok {
		return
	}
	regID := r.PathValue("id")
	// The mark the press is about to change, so a late player who now arrives
	// can have the "(OTW)" bracket marker taken off.
	before, err := s.checkSvc.Registration(r.Context(), regID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	reg, err := s.checkSvc.Confirm(r.Context(), regID, mark)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	label := "Verified"
	if reg.CheckinMark.ArrivingLate() {
		label = "Arriving late"
	}
	brErr := s.addToBracketAtDesk(r.Context(), regID)
	renameNote := ""
	if before.CheckinMark.ArrivingLate() && !reg.CheckinMark.ArrivingLate() && reg.ChallongeParticipantID != "" {
		if err := s.bracketSvc.RenameInBracket(r.Context(), regID); err != nil {
			renameNote = fmt.Sprintf(" The bracket name still says (OTW): %v.", err)
		} else {
			renameNote = " The (OTW) marker is off the bracket name."
		}
	}
	if brErr != nil {
		money := "payment marked paid"
		if reg.CheckinMark.ArrivingLate() {
			money = "the fee is still due at the desk"
		}
		writeError(w, http.StatusBadGateway, fmt.Sprintf(
			"%s ✓ — %s, but the Challonge add failed (%v). The player is confirmed; run the event sync to retry.%s",
			label, money, brErr, renameNote))
		return
	}
	d, err := s.checkSvc.AdminDetail(r.Context(), regID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": adminRegistrationView(d, isAdminRequest(r)),
		"mark":         reg.CheckinMark,
		// The detail is read after the bracket add, so its registration is the
		// one that knows the player is now in the bracket — the row Confirm
		// returned predates that write.
		"message": confirmMessage(label, d.Registration) + renameNote,
	})
}

// confirmMessage explains what the desk press did to the bracket as well as to
// the registration — the two are separate steps in the store, and the admin
// should not have to guess which one happened (AC-R5.1/AC-R6.2).
func confirmMessage(label string, reg domain.Registration) string {
	// D102 — Verified means the player is at the table and paid; Arriving Late
	// means verified but still owing the entry fee when they turn up.
	money := "payment marked paid"
	if !reg.PaymentSettled() {
		money = "the fee is still due at the desk"
	}
	switch {
	case reg.Status == domain.RegStatusAddedToBracket:
		if reg.CheckinMark.ArrivingLate() {
			return label + " ✓ — " + money + " and the player is in the Challonge bracket; their name ends with (OTW) until they are marked Verified."
		}
		return label + " ✓ — " + money + " and the player is in the Challonge bracket."
	case reg.ChallongeParticipantID != "":
		return label + " ✓ — " + money + " (already in the bracket)."
	default:
		return label + " ✓ — " + money + ". No bracket is linked to this event yet, so the player will be added on the next sync."
	}
}

// addToBracketAtDesk runs the R6.1 bracket add that follows a desk press. The
// three expected outcomes (added, already in, no link) are all successes of the
// verification; only a Challonge failure is returned, so the caller can report
// it without touching the verification that already happened (AC-R6.2/6.3).
func (s *Server) addToBracketAtDesk(ctx context.Context, regID string) error {
	_, err := s.bracketSvc.AddToBracket(ctx, regID)
	switch {
	case err == nil, errors.Is(err, domain.ErrAlreadyInBracket), errors.Is(err, domain.ErrNoBracket):
		return nil
	default:
		return err
	}
}

// readCheckinMark reads the desk button's mark from the request body. The body
// is optional — absent (or an empty field) is Verified, the desk's default
// press — so a caller that predates the two buttons still verifies.
func readCheckinMark(w http.ResponseWriter, r *http.Request) (domain.CheckinMark, bool) {
	var in struct {
		Mark string `json:"mark"`
	}
	if err := readJSON(r, &in); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return "", false
	}
	mark, err := domain.ParseCheckinMark(in.Mark)
	if err != nil {
		writeError(w, http.StatusBadRequest, `mark must be "verified" or "arriving_late"`)
		return "", false
	}
	return mark, true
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
		"registration": adminRegistrationView(d, isAdminRequest(r)),
		"message":      "retake requested",
	})
}

// handleAdminBey records or corrects one bey's parts from the admin's device.
func (s *Server) handleAdminBey(w http.ResponseWriter, r *http.Request) {
	in, ok := readBeyJSON(w, r)
	if !ok {
		return
	}
	b, err := s.checkSvc.AdminBey(r.Context(), r.PathValue("id"),
		strings.TrimSpace(r.FormValue("bey_id")), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"bey":     participantBeyView(b),
		"message": "bey parts recorded",
	})
}

// handleAdminDeckPhoto stores an admin-captured photo of the whole deck.
func (s *Server) handleAdminDeckPhoto(w http.ResponseWriter, r *http.Request) {
	photo, ok := readPhotoFile(w, r)
	if !ok {
		return
	}
	if err := s.checkSvc.AdminDeckPhoto(r.Context(), r.PathValue("id"), photo); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"message": "deck photo captured",
	})
}

// handleAddToBracket adds a verified registration to the bracket the admin
// linked to the event (R6). An event with no link is a 409 — the app never
// creates a tournament — and a Challonge failure surfaces as 502, leaving the
// registration `confirmed` so the admin can retry (AC-R6.2/6.3).
func (s *Server) handleAddToBracket(w http.ResponseWriter, r *http.Request) {
	reg, err := s.bracketSvc.AddToBracket(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": map[string]any{
			"id":                       reg.ID,
			"status":                   reg.Status,
			"challonge_participant_id": reg.ChallongeParticipantID,
		},
		"message": "added to the Challonge bracket",
	})
}

// handleSyncToBracket is the event-card action: add every verified participant
// to the event's linked bracket (R6.5). The response summarises the run so the
// admin sees what was added, what was skipped (already in / not verified), and
// any per-registration failures.
func (s *Server) handleSyncToBracket(w http.ResponseWriter, r *http.Request) {
	stats, err := s.bracketSvc.SyncConfirmedToBracket(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	fails := []map[string]any{}
	for _, f := range stats.Failures {
		fails = append(fails, map[string]any{
			"registration_id": f.RegistrationID, "username": f.Username, "error": f.Error,
		})
	}
	msg := fmt.Sprintf("Challonge bracket · %d added, %d already in the bracket, %d not verified yet",
		stats.Added, stats.AlreadyAdded, stats.NotConfirmed)
	if len(fails) > 0 {
		msg += fmt.Sprintf(" · %d failed (retry will only add those)", len(fails))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bracket_url":   stats.BracketURL,
		"added":         stats.Added,
		"already_added": stats.AlreadyAdded,
		"not_confirmed": stats.NotConfirmed,
		"failures":      fails,
		"message":       msg,
	})
}

// --- helpers ---

// readBeyJSON parses a JSON bey declaration (parts by catalog id).
func readBeyJSON(w http.ResponseWriter, r *http.Request) (checkin.BeyInput, bool) {
	var in struct {
		BladeID       string `json:"blade_id"`
		ChipID        string `json:"chip_id"`
		OverBladeID   string `json:"over_blade_id"`
		AssistBladeID string `json:"assist_blade_id"`
		RatchetID     string `json:"ratchet_id"`
		BitID         string `json:"bit_id"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return checkin.BeyInput{}, false
	}
	// Absent CX slots come through as "" — a Basic bey simply leaves them unset.
	return checkin.BeyInput{
		BladeID:       strings.TrimSpace(in.BladeID),
		ChipID:        strings.TrimSpace(in.ChipID),
		OverBladeID:   strings.TrimSpace(in.OverBladeID),
		AssistBladeID: strings.TrimSpace(in.AssistBladeID),
		RatchetID:     strings.TrimSpace(in.RatchetID),
		BitID:         strings.TrimSpace(in.BitID),
	}, true
}

// readPhotoFile parses the "photo" file out of a multipart form. Validation of
// the image itself happens in the service (AC-R4.2).
func readPhotoFile(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "expected a multipart form with a photo", "photo_upload_invalid")
		return nil, false
	}
	f, _, err := r.FormFile("photo")
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "expected a photo file field", "photo_upload_invalid")
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "could not read photo", "photo_upload_invalid")
		return nil, false
	}
	return data, true
}

func deckPhotoURL(regID string) string {
	return "/api/registrations/" + regID + "/deck-photo"
}

func participantBeyView(b domain.Bey) map[string]any {
	return map[string]any{
		"id":              b.ID,
		"blade_id":        b.BladeID,
		"chip_id":         b.ChipID,
		"over_blade_id":   b.OverBladeID,
		"assist_blade_id": b.AssistBladeID,
		"ratchet_id":      b.RatchetID,
		"bit_id":          b.BitID,
		"source":          b.Source,
		"created_at":      b.CreatedAt,
	}
}

func adminRegistrationView(d checkin.AdminDetailView, includeEmail bool) map[string]any {
	m := map[string]any{
		"id":             d.Registration.ID,
		"event_id":       d.Registration.EventID,
		"user_id":        d.Registration.UserID,
		"username":       d.Username,
		"status":         d.Registration.Status,
		"mark":           d.Registration.CheckinMark,
		"arriving_late":  d.Registration.CheckinMark.ArrivingLate(),
		"self_late":      d.Registration.SelfLate(),
		"at_desk":        d.Registration.AtDesk(),
		"awaiting_desk":  d.Registration.AwaitingDesk(),
		"paid":           d.Registration.PaymentSettled(),
		"admin_note":     d.Registration.AdminNote,
		"created_at":     d.Registration.CreatedAt,
		"event":          eventView(d.Event),
		"beys":           beyMetaViews(d.Beys),
		"has_deck_photo": d.HasDeckPhoto,
		"deck_photo_url": deckPhotoURL(d.Registration.ID),
	}
	// D91 — see handleEventQueue: email is superadmin-only.
	if includeEmail {
		m["email"] = d.UserEmail
	}
	// The admin manages the proof code; it is only ever exposed over HTTPS to
	// authorized sessions and still hidden from the participant until confirmed.
	m["proof_code"] = d.Registration.ProofCode
	if d.Registration.AtDeskAt != nil {
		m["at_desk_at"] = d.Registration.AtDeskAt
	}
	if d.Registration.ConfirmedAt != nil {
		m["confirmed_at"] = d.Registration.ConfirmedAt
	}
	return m
}

func beyMetaViews(beys []checkin.BeyMeta) []map[string]any {
	out := []map[string]any{}
	for _, b := range beys {
		out = append(out, map[string]any{
			"id":                b.ID,
			"blade_id":          b.BladeID,
			"blade_name":        b.BladeName,
			"chip_id":           b.ChipID,
			"chip_name":         b.ChipName,
			"over_blade_id":     b.OverBladeID,
			"over_blade_name":   b.OverBladeName,
			"assist_blade_id":   b.AssistBladeID,
			"assist_blade_name": b.AssistBladeName,
			"ratchet_id":        b.RatchetID,
			"ratchet_name":      b.RatchetName,
			"bit_id":            b.BitID,
			"bit_name":          b.BitName,
			"source":            b.Source,
			"created_at":        b.CreatedAt,
		})
	}
	return out
}
