package api

import (
	"net/http"
	"testing"
	"time"
)

func loginToken(t *testing.T, h http.Handler, email string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"`+email+`","password":"password123"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: got %d; body=%v", email, rec.Code, body)
	}
	tok, _ := body["token"].(string)
	if tok == "" {
		t.Fatal("expected token")
	}
	return tok
}

// R1.6 (HTTP): an existing admin lists accounts and promotes one in-app. The
// role rides in the token, so the promoted user only becomes an admin after
// signing in again — and then can actually create a season.
func TestAdminUsers_HTTP(t *testing.T) {
	h := newTestServer(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	registerToken(t, h, "player@example.com", "blader_one")

	// A participant may not read the user list or change roles.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/users", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list: got %d, want 401", rec.Code)
	}
	player := loginToken(t, h, "player@example.com")
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/users", "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("participant list: got %d, want 403", rec.Code)
	}

	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %d; body=%v", rec.Code, body)
	}
	users, _ := body["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("users = %v, want 2", body["users"])
	}
	first := users[0].(map[string]any)
	second := users[1].(map[string]any)
	if first["role"] != "admin" || second["role"] != "participant" {
		t.Fatalf("roles = %v/%v, want the bootstrap admin first", first["role"], second["role"])
	}
	if first["created_at"] == nil {
		t.Fatalf("user view is missing created_at: %v", first)
	}
	playerID, _ := second["id"].(string)
	if playerID == "" {
		t.Fatal("player id missing")
	}
	// No secrets in the admin list.
	if _, leaked := first["password_hash"]; leaked {
		t.Fatal("user view must not carry password_hash")
	}

	// Promote, then re-login: the fresh token is the one that carries admin.
	rec, body = doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"role":"admin"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("promote: got %d; body=%v", rec.Code, body)
	}
	promoted, _ := body["user"].(map[string]any)
	if promoted["role"] != "admin" {
		t.Fatalf("promoted = %v", promoted["role"])
	}
	if msg, _ := body["message"].(string); msg == "" {
		t.Fatalf("message is empty: %v", body)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/users", "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("stale token: got %d, want 403 (the role lives in the token)", rec.Code)
	}
	player = loginToken(t, h, "player@example.com")
	if seasonID := createSeason(t, h, player); seasonID == "" {
		t.Fatal("promoted admin could not create a season")
	}

	// Demoting is allowed while another admin remains...
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"role":"participant"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("demote with another admin present: got %d; body=%v", rec.Code, body)
	}
	// ...but the last admin cannot be removed: that would lock everyone out.
	adminID, _ := first["id"].(string)
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+adminID, `{"role":"participant"}`, admin); rec.Code != http.StatusConflict {
		t.Fatalf("demote the last admin: got %d; body=%v, want 409", rec.Code, body)
	}

	// Unknown roles and unknown users are rejected, not silently ignored.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"role":"superuser"}`, admin); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown role: got %d, want 422", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/admin/users/nope", `{"role":"admin"}`, admin); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown user: got %d, want 404", rec.Code)
	}

	// D86 — an admin can rename an account from the same endpoint.
	rec, body = doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"username":"Wafi Bey"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: got %d; body=%v", rec.Code, body)
	}
	renamed, _ := body["user"].(map[string]any)
	if renamed["username"] != "Wafi Bey" {
		t.Fatalf("renamed = %v, want Wafi Bey", renamed["username"])
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"username":"THEADMIN"}`, admin); rec.Code != http.StatusConflict {
		t.Fatalf("rename onto a taken name: got %d, want 409", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"username":"-wafi"}`, admin); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("rename to an invalid name: got %d, want 422", rec.Code)
	}
}

// D87 — the desk role works the registration half of the admin surface and is
// refused the superadmin half.
func TestD87_StaffCanWorkRegistrationsButNotAdminister(t *testing.T) {
	h := newTestServer(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	registerToken(t, h, "player@example.com", "blader_one")

	_, body := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	users, _ := body["users"].([]any)
	playerID, _ := users[1].(map[string]any)["id"].(string)
	if playerID == "" {
		t.Fatal("player id missing")
	}
	rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"role":"staff"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("make staff: got %d; body=%v", rec.Code, body)
	}
	if got := body["user"].(map[string]any)["role"]; got != "staff" {
		t.Fatalf("role = %v, want staff", got)
	}

	staff := loginToken(t, h, "player@example.com")
	seasonID := createSeason(t, h, admin)
	eventID := createEventFor(t, h, admin, seasonID)

	// Allowed: the desk's entry point and the event queue.
	if rec, body := doJSON(t, h, http.MethodGet, "/api/admin/events", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff list events: got %d; body=%v", rec.Code, body)
	}
	if rec, body := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff event queue: got %d; body=%v", rec.Code, body)
	}

	// Refused: seasons, events, accounts and roles stay superadmin-only.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/seasons", seasonBody(time.Now()), staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff create season: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "draft", ""), staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff create event: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/users", "", staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff list accounts: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"role":"admin"}`, staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff change role: got %d, want 403", rec.Code)
	}
}
