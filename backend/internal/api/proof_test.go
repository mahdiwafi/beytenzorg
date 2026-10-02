package api

import (
	"net/http"
	"strings"
	"testing"
)

// R5.5 (HTTP): the admin scans the participant's QR and lands on the same
// registration view the review queue serves — no scrolling to find a username.
func TestRegistrationByProofHTTP(t *testing.T) {
	h, _, admin, player, _, regID := setupFlow(t, true)

	// Confirm, then read the code the participant now holds on their phone.
	if rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("confirm: got %d; body=%v", rec.Code, body)
	}
	_, single := doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	code, _ := single["registration"].(map[string]any)["proof_code"].(string)
	if code == "" {
		t.Fatalf("no proof code to scan: %v", single)
	}

	// Admin-only: the code identifies a person, it does not authorise the add.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/proofs/"+code, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous scan: got %d, want 401", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/proofs/"+code, "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("player scan: got %d, want 403", rec.Code)
	}

	// A lowercase code (typed by hand) resolves to the same registration.
	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/proofs/"+strings.ToLower(code), "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("scan: got %d; body=%v", rec.Code, body)
	}
	d, _ := body["registration"].(map[string]any)
	if d["id"] != regID || d["username"] != "blader_one" || d["proof_code"] != code {
		t.Fatalf("scanned registration = %v", d)
	}
	if d["event"] == nil || d["beys"] == nil {
		t.Fatalf("scan must answer with the full detail view: %v", d)
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/admin/proofs/NOSUCH99", "", admin)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown code: got %d, want 404", rec.Code)
	}
}
