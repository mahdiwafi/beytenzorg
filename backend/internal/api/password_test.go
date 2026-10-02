package api

import (
	"net/http"
	"testing"
)

// R1.7 (HTTP): request → admin issues a temp password → the player signs in
// with it and changes it. The request endpoint never reveals who has an account.
func TestPasswordReset_HTTP(t *testing.T) {
	h := newTestServer(t)
	registerToken(t, h, "admin@example.com", "theadmin")
	registerToken(t, h, "player@example.com", "blader_one")
	player := loginToken(t, h, "player@example.com")
	admin := loginToken(t, h, "admin@example.com")

	// Anyone may ask, and the answer is identical for a known and unknown email.
	rec, known := doJSON(t, h, http.MethodPost, "/api/auth/password-reset/request",
		`{"email":"player@example.com"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("request: got %d; body=%v", rec.Code, known)
	}
	rec, unknown := doJSON(t, h, http.MethodPost, "/api/auth/password-reset/request",
		`{"email":"ghost@example.com"}`, "")
	if rec.Code != http.StatusOK || unknown["message"] != known["message"] {
		t.Fatalf("unknown email leaks account existence: %d / %v", rec.Code, unknown)
	}

	// The request shows up in the admin's user list.
	_, body := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	users, _ := body["users"].([]any)
	var playerID string
	var requested bool
	for _, raw := range users {
		u := raw.(map[string]any)
		if u["username"] == "blader_one" {
			playerID, _ = u["id"].(string)
			requested, _ = u["password_reset_requested"].(bool)
		}
	}
	if playerID == "" {
		t.Fatalf("player not in user list: %v", users)
	}
	if !requested {
		t.Fatal("the admin list should show the reset request")
	}

	// A participant cannot issue a reset.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/users/"+playerID+"/reset-password", "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("participant issue: got %d, want 403", rec.Code)
	}

	// The admin issues one and gets the temp password back exactly once.
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/users/"+playerID+"/reset-password", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue: got %d; body=%v", rec.Code, body)
	}
	temp, _ := body["password"].(string)
	if len(temp) < 8 {
		t.Fatalf("temp password = %q", temp)
	}
	// Issuing clears the request flag.
	_, body = doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	for _, raw := range body["users"].([]any) {
		u := raw.(map[string]any)
		if u["id"] == playerID && u["password_reset_requested"] == true {
			t.Fatal("the request flag should be cleared once a reset is issued")
		}
	}

	// The temp password signs in.
	rec, body = doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"player@example.com","password":"`+temp+`"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login with temp password: got %d; body=%v", rec.Code, body)
	}
	tok, _ := body["token"].(string)

	// Changing it needs the current password and a long-enough new one.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/me/password", `{"current_password":"wrong","new_password":"brandnew123"}`, tok); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong current: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/me/password", `{"current_password":"`+temp+`","new_password":"short"}`, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short new password: got %d, want 422", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/me/password", `{"current_password":"`+temp+`","new_password":"brandnew123"}`, tok); rec.Code != http.StatusOK {
		t.Fatalf("change: got %d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/auth/login", `{"email":"player@example.com","password":"brandnew123"}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("login with new password: got %d", rec.Code)
	}
	// Anonymous callers cannot change a password.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/me/password", `{"current_password":"x","new_password":"brandnew123"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous change: got %d, want 401", rec.Code)
	}
}
