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
	player := registerToken(t, h, "player@example.com", "blader_one")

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
	rec, evBody := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create open event: got %d; body=%v", rec.Code, evBody)
	}
	eventID, _ := evBody["id"].(string)
	if eventID == "" {
		t.Fatal("event id missing")
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", "", player); rec.Code != http.StatusCreated {
		t.Fatalf("player register: got %d; body=%v", rec.Code, body)
	}

	// Allowed: the desk's entry point and the event queue.
	if rec, body := doJSON(t, h, http.MethodGet, "/api/admin/events", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff list events: got %d; body=%v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations", "", staff)
	if rec.Code != http.StatusOK {
		t.Fatalf("staff event queue: got %d; body=%v", rec.Code, body)
	}
	staffRows, _ := body["registrations"].([]any)
	if len(staffRows) != 1 {
		t.Fatalf("staff queue rows = %d, want 1", len(staffRows))
	}
	staffRow, _ := staffRows[0].(map[string]any)
	regID, _ := staffRow["id"].(string)
	// D91 — the desk works the player, never the account email.
	if _, ok := staffRow["email"]; ok {
		t.Fatalf("staff queue leaked email: %v", staffRow)
	}
	if rec, body := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+regID, "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff registration detail: got %d; body=%v", rec.Code, body)
	} else if reg, _ := body["registration"].(map[string]any); reg != nil {
		if _, ok := reg["email"]; ok {
			t.Fatalf("staff registration detail leaked email: %v", reg)
		}
	}

	// The same two views still carry the email for the superadmin, so it is
	// hidden from the desk rather than removed from the app.
	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin event queue: got %d; body=%v", rec.Code, body)
	}
	adminRows, _ := body["registrations"].([]any)
	if len(adminRows) != 1 {
		t.Fatalf("admin queue rows = %d, want 1", len(adminRows))
	}
	adminRow, _ := adminRows[0].(map[string]any)
	if got := adminRow["email"]; got != "player@example.com" {
		t.Fatalf("admin queue email = %v, want player@example.com", got)
	}
	if rec, body := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+regID, "", admin); rec.Code != http.StatusOK {
		t.Fatalf("admin registration detail: got %d; body=%v", rec.Code, body)
	} else if reg, _ := body["registration"].(map[string]any); reg["email"] != "player@example.com" {
		t.Fatalf("admin registration detail email = %v", reg["email"])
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
	// D91 — the event lifecycle and both bracket→board syncs stay superadmin-only,
	// even though the desk can see the event and work its queue.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/events/"+eventID, `{"status":"closed"}`, staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff change event status: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/events/"+eventID+"/sync-ratings", "", staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff sync ratings: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/events/"+eventID+"/sync-to-bracket", "", staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff sync to bracket: got %d, want 403", rec.Code)
	}
}

// D93 — completed events are history on the desk. Staff never receive them in
// the admin event list; the admin still does, so the console can reveal them
// behind its Show completed control.
func TestD93_StaffEventListOmitsCompletedEvents(t *testing.T) {
	h := newTestServer(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	registerToken(t, h, "player@example.com", "blader_one")

	_, body := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	users, _ := body["users"].([]any)
	playerID := ""
	for _, raw := range users {
		u, _ := raw.(map[string]any)
		if u["username"] == "blader_one" {
			playerID, _ = u["id"].(string)
		}
	}
	if playerID == "" {
		t.Fatal("player id missing")
	}
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"role":"staff"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("make staff: got %d; body=%v", rec.Code, body)
	}
	staff := loginToken(t, h, "player@example.com")
	seasonID := createSeason(t, h, admin)

	rec, openBody := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create open event: got %d; body=%v", rec.Code, openBody)
	}
	openID, _ := openBody["id"].(string)
	rec, doneBody := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "completed", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create completed event: got %d; body=%v", rec.Code, doneBody)
	}
	completedID, _ := doneBody["id"].(string)

	eventIDs := func(body map[string]any) map[string]bool {
		ids := map[string]bool{}
		events, _ := body["events"].([]any)
		for _, raw := range events {
			if ev, ok := raw.(map[string]any); ok {
				if id, _ := ev["id"].(string); id != "" {
					ids[id] = true
				}
			}
		}
		return ids
	}

	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events", "", staff)
	if rec.Code != http.StatusOK {
		t.Fatalf("staff list events: got %d; body=%v", rec.Code, body)
	}
	staffIDs := eventIDs(body)
	if !staffIDs[openID] {
		t.Fatalf("staff list is missing the open event: %v", staffIDs)
	}
	if staffIDs[completedID] {
		t.Fatalf("staff list leaked the completed event: %v", staffIDs)
	}

	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list events: got %d; body=%v", rec.Code, body)
	}
	adminIDs := eventIDs(body)
	if !adminIDs[openID] || !adminIDs[completedID] {
		t.Fatalf("admin list = %v, want both open and completed", adminIDs)
	}
}

// D96 — the account switchboard filters: a role, disabled accounts, and the
// accounts waiting on a reset all narrow on the server, so the chips are one
// request each and cannot drift from the rows they show.
func TestD96_AccountListFilters(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	registerToken(t, h, "player@example.com", "blader_one")
	registerToken(t, h, "desk@example.com", "desk_one")
	registerToken(t, h, "off@example.com", "off_one")
	registerToken(t, h, "reset@example.com", "reset_one")

	_, list := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+userIDByName(t, list, "desk_one"), `{"role":"staff"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("make desk: got %d; body=%v", rec.Code, body)
	}
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+userIDByName(t, list, "off_one"), `{"disabled":true}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("disable: got %d; body=%v", rec.Code, body)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/auth/password-reset/request", `{"email":"reset@example.com"}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("reset request: got %d", rec.Code)
	}

	names := func(filter string) map[string]bool {
		t.Helper()
		rec, body := doJSON(t, h, http.MethodGet, "/api/admin/users?filter="+filter, "", admin)
		if rec.Code != http.StatusOK {
			t.Fatalf("filter %q: got %d; body=%v", filter, rec.Code, body)
		}
		out := map[string]bool{}
		users, _ := body["users"].([]any)
		for _, raw := range users {
			u, _ := raw.(map[string]any)
			name, _ := u["username"].(string)
			out[name] = true
		}
		return out
	}

	if got := names("participant"); len(got) != 3 || !got["blader_one"] || !got["off_one"] || !got["reset_one"] {
		t.Fatalf("participant filter = %v, want the three players", got)
	}
	if got := names("staff"); len(got) != 1 || !got["desk_one"] {
		t.Fatalf("staff filter = %v, want only desk_one", got)
	}
	if got := names("admin"); len(got) != 1 || !got["theadmin"] {
		t.Fatalf("admin filter = %v, want only theadmin", got)
	}
	if got := names("disabled"); len(got) != 1 || !got["off_one"] {
		t.Fatalf("disabled filter = %v, want only off_one", got)
	}
	if got := names("reset_requested"); len(got) != 1 || !got["reset_one"] {
		t.Fatalf("reset filter = %v, want only reset_one", got)
	}
}
