package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// R1.11 — every refusal a screen shows carries a stable `code` beside its
// message, so the screen writes the sentence in the reader's language instead
// of printing this English prose. The two that deliberately carry none are the
// third-party diagnostic (Challonge's own words) and an internal failure.
func TestR1_11_EveryRefusalCarriesACode(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		// Sign-in and sign-up.
		{domain.ErrEmailTaken, http.StatusConflict, "email_taken"},
		{domain.ErrUsernameTaken, http.StatusConflict, "username_taken"},
		{domain.ErrInvalidEmail, http.StatusUnprocessableEntity, "invalid_email"},
		{domain.ErrInvalidUsername, http.StatusUnprocessableEntity, "invalid_username"},
		{domain.ErrWeakPassword, http.StatusUnprocessableEntity, "weak_password"},
		{domain.ErrInvalidInput, http.StatusUnprocessableEntity, "invalid_input"},
		{domain.ErrWrongPassword, http.StatusUnauthorized, "wrong_credentials"},
		{domain.ErrGoogleMismatch, http.StatusUnauthorized, "google_unavailable"},
		{domain.ErrAccountDisabled, http.StatusForbidden, "account_disabled"},

		// Events, registration and the player's own marks.
		{domain.ErrEventNotOpen, http.StatusUnprocessableEntity, "event_not_open"},
		{domain.ErrAlreadyRegistered, http.StatusConflict, "already_registered"},
		{domain.ErrNotCancellable, http.StatusConflict, "not_cancellable"},
		{domain.ErrLateMarkClosed, http.StatusConflict, "late_mark_closed"},
		{domain.ErrAtDeskClosed, http.StatusConflict, "at_desk_closed"},
		{domain.ErrNotConfirmed, http.StatusUnprocessableEntity, "not_confirmed"},
		{domain.ErrRegistrationChanged, http.StatusConflict, "registration_changed"},

		// The deck.
		{domain.ErrPartUnavailable, http.StatusUnprocessableEntity, "part_unavailable"},
		{domain.ErrInvalidImage, http.StatusUnprocessableEntity, "invalid_image"},
		{domain.ErrBeyNotEditable, http.StatusUnprocessableEntity, "bey_not_editable"},
		{domain.ErrDeckFull, http.StatusUnprocessableEntity, "deck_full"},
		{domain.ErrBeyComposition, http.StatusUnprocessableEntity, "bey_composition"},
		{domain.ErrOverBladeNeedsExpand, http.StatusUnprocessableEntity, "over_blade_needs_expand"},
		{domain.ErrRatchetRestricted, http.StatusUnprocessableEntity, "ratchet_restricted"},
		{domain.ErrPartRepeated, http.StatusUnprocessableEntity, "part_repeated"},

		// Family.
		{domain.ErrAlreadyInFamily, http.StatusConflict, "already_in_family"},
		{domain.ErrAlreadyFamilyManager, http.StatusConflict, "already_family_manager"},
		{domain.ErrFamilyNotDraft, http.StatusConflict, "family_not_draft"},
		{domain.ErrFamilyNotActive, http.StatusConflict, "family_not_active"},
		{domain.ErrFamilyPending, http.StatusConflict, "family_pending"},
		{domain.ErrFamilyLeader, http.StatusConflict, "family_leader"},
		{domain.ErrFamilyMemberInactive, http.StatusConflict, "family_member_inactive"},
		{domain.ErrFamilyReviewLocked, http.StatusConflict, "family_review_locked"},
		{domain.ErrFamilyLeaderRemove, http.StatusConflict, "family_leader_remove"},
		{domain.ErrFamilyNeedsMember, http.StatusUnprocessableEntity, "family_needs_member"},
		{domain.ErrFamilyUpdateEmpty, http.StatusUnprocessableEntity, "family_update_empty"},
		{domain.ErrFamilyManagerOnly, http.StatusForbidden, "family_manager_only"},
		{domain.ErrInviteExpired, http.StatusGone, "invite_expired"},
		{domain.ErrInviteUsed, http.StatusGone, "invite_used"},
		{domain.ErrInviteRevoked, http.StatusGone, "invite_revoked"},
		{domain.ErrInviteUnavailable, http.StatusGone, "invite_unavailable"},

		// Admin.
		{domain.ErrSeasonNameTaken, http.StatusConflict, "season_name_taken"},
		{domain.ErrPartNameTaken, http.StatusConflict, "part_name_taken"},
		{domain.ErrLastAdmin, http.StatusConflict, "last_admin"},
		{domain.ErrEventHasResults, http.StatusConflict, "event_has_results"},
		{domain.ErrNoBracket, http.StatusConflict, "no_bracket"},
		{domain.ErrBracketUnfinished, http.StatusConflict, "bracket_unfinished"},
		{domain.ErrAlreadyInBracket, http.StatusConflict, "already_in_bracket"},
		{domain.ErrNotFound, http.StatusNotFound, "not_found"},

		// Deliberately uncoded: Challonge's own words reach the admin raw, and
		// an unexpected failure says only "internal error".
		{fmt.Errorf("%w: 422 has already been taken", domain.ErrChallonge), http.StatusBadGateway, ""},
		{errors.New("boom"), http.StatusInternalServerError, ""},
	}

	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeDomainError(rec, c.err)

		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%v: response is not JSON: %v", c.err, err)
		}
		if rec.Code != c.status {
			t.Errorf("%v: status = %d, want %d", c.err, rec.Code, c.status)
		}
		if got := body["code"]; got != c.code {
			t.Errorf("%v: code = %q, want %q", c.err, got, c.code)
		}
		if body["error"] == "" {
			t.Errorf("%v: the human message went missing", c.err)
		}
	}
}

// R1.11 — a wrapped rule keeps its detail: the deck editor shows which part was
// repeated, so the code rides along with the sentence rather than replacing it.
func TestR1_11_WrappedRuleKeepsItsDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	writeDomainError(rec, fmt.Errorf("%w: Metal Needle", domain.ErrPartRepeated))

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body["code"] != "part_repeated" {
		t.Fatalf("code = %q, want part_repeated", body["code"])
	}
	if got, want := body["error"], "a part may only be used once per deck: Metal Needle"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
}

// R1.11 — the two role guards answer with their own code, so the desk page can
// say "this needs a desk account" without reading the English.
func TestR1_11_RoleRefusalsCarryACode(t *testing.T) {
	h := newTestServer(t)
	registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")

	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/users", "", player)
	if rec.Code != http.StatusForbidden || body["code"] != "admin_only" {
		t.Fatalf("admin route as a participant: %d %v, want 403 admin_only", rec.Code, body["code"])
	}

	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events", "", player)
	if rec.Code != http.StatusForbidden || body["code"] != "staff_only" {
		t.Fatalf("desk route as a participant: %d %v, want 403 staff_only", rec.Code, body["code"])
	}
}

// R1.11 — a session that is missing or expired is its own code too, so the app
// drops the stale token without comparing the server's English.
func TestR1_11_TokenRefusalsCarryACode(t *testing.T) {
	h := newTestServer(t)

	rec, body := doJSON(t, h, http.MethodGet, "/api/auth/me", "", "")
	if rec.Code != http.StatusUnauthorized || body["code"] != "token_missing" {
		t.Fatalf("no token: %d %v, want 401 token_missing", rec.Code, body["code"])
	}

	rec, body = doJSON(t, h, http.MethodGet, "/api/auth/me", "", "not.a.real.token")
	if rec.Code != http.StatusUnauthorized || body["code"] != "token_invalid" {
		t.Fatalf("bad token: %d %v, want 401 token_invalid", rec.Code, body["code"])
	}
}

// R1.11 — the admin's reject refusal is one of the few that lives outside
// writeDomainError and is still shown on a screen: the note is checked before
// the family is looked up, so the admin gets a sentence instead of prose.
func TestR1_11_HandlerRefusalsCarryACode(t *testing.T) {
	h := newTestServer(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/families/whatever/reject", `{"note":""}`, admin)
	if rec.Code != http.StatusUnprocessableEntity || body["code"] != "note_required" {
		t.Fatalf("reject without a note: %d %v, want 422 note_required", rec.Code, body["code"])
	}
}
