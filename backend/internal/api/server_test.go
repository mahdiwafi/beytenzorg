package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/auth"
	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/events"
	"github.com/mahdiwafi/beytenzorg/backend/internal/family"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/profile"
	"github.com/mahdiwafi/beytenzorg/backend/internal/ratingsync"
	"github.com/mahdiwafi/beytenzorg/backend/internal/registration"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	return newServerInstance(t).Handler()
}

// newServerInstance is newTestServer with the Server itself in hand, so a test
// can reach the rate limiter it was built with (R1.8).
func newServerInstance(t *testing.T) *Server {
	t.Helper()
	st := store.NewMemoryStore()
	issuer := auth.NewTokenIssuer([]byte("test-secret-32-bytes-minimum!!"), time.Hour)
	authSvc := auth.NewAccountService(st, issuer, nil, auth.Config{BootstrapAdmin: true})
	eventsSvc := events.NewService(st)
	familySvc := family.NewService(st)
	regSvc := registration.NewService(st, familySvc)
	checkSvc := checkin.NewService(st)
	bracketSvc := bracket.NewService(st)
	standingsSvc := standings.NewService(st)
	return NewServer(authSvc, eventsSvc, regSvc, checkSvc, bracketSvc, standingsSvc, ratingsync.NewService(st, bracketSvc, standingsSvc), profile.NewService(st, standingsSvc), familySvc)
}

func doJSON(t *testing.T, h http.Handler, method, path, body string, token string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return doJSONFrom(t, h, method, path, body, token, "")
}

// doJSONFrom is doJSON with the caller's IP set through X-Forwarded-For, which
// is how the app's proxy presents a client to the rate limiter (R1.8).
func doJSONFrom(t *testing.T, h http.Handler, method, path, body, token, ip string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var rdr *bytes.Reader
	if body == "" {
		rdr = bytes.NewReader(nil)
	} else {
		rdr = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var parsed map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	}
	return rec, parsed
}

// AC-R1.3: protected endpoint returns 401 for missing/invalid token.
func TestAC_R1_3_ProtectedEndpointReturns401(t *testing.T) {
	h := newTestServer(t)

	rec, _ := doJSON(t, h, http.MethodGet, "/api/auth/me", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: got %d, want 401", rec.Code)
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/auth/me", "", "not.a.real.token")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token: got %d, want 401", rec.Code)
	}
}

// End-to-end: register -> access /me with the returned token.
func TestRegisterThenMe(t *testing.T) {
	h := newTestServer(t)

	rec, body := doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"player@example.com","password":"password123","username":"blader_one"}`, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d, want 201; body=%v", rec.Code, body)
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatal("expected a token in register response")
	}

	rec, me := doJSON(t, h, http.MethodGet, "/api/auth/me", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("me: got %d, want 200", rec.Code)
	}
	if me["username"] != "blader_one" {
		t.Fatalf("me.username = %v, want blader_one", me["username"])
	}
	if me["role"] != "admin" {
		t.Fatalf("first account should be admin, got %v", me["role"])
	}
}

// End-to-end: duplicate username -> 409; weak password -> 422.
func TestRegisterValidationStatusCodes(t *testing.T) {
	h := newTestServer(t)

	doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"a@example.com","password":"password123","username":"same_name"}`, "")

	rec, _ := doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"b@example.com","password":"password123","username":"same_name"}`, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate username: got %d, want 409", rec.Code)
	}

	// D85 — case does not make a new name.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"case@example.com","password":"password123","username":"Same_Name"}`, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("case-only duplicate username: got %d, want 409", rec.Code)
	}

	// D85 — spaces and punctuation are accepted inside the name.
	if rec, body := doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"spaced@example.com","password":"password123","username":"Wafi Bey"}`, ""); rec.Code != http.StatusCreated {
		t.Fatalf("spaced username: got %d (%v), want 201", rec.Code, body)
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"c@example.com","password":"short","username":"valid_user"}`, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("weak password: got %d, want 422", rec.Code)
	}
}
