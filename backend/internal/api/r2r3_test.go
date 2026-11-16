package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/auth"
	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/events"
	"github.com/mahdiwafi/beytenzorg/backend/internal/family"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/profile"
	"github.com/mahdiwafi/beytenzorg/backend/internal/ratingsync"
	"github.com/mahdiwafi/beytenzorg/backend/internal/registration"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// newApp builds a full test server and returns it together with the store so
// tests can seed confirmation state directly.
func newApp(t *testing.T) (http.Handler, *store.MemoryStore) {
	t.Helper()
	st := store.NewMemoryStore()
	return newAppWithStore(t, st), st
}

// newAppWithStore builds the test server around a store the caller owns, so a
// test can watch what the handlers ask of it (AC-R9.6).
func newAppWithStore(t *testing.T, st store.Store) http.Handler {
	t.Helper()
	issuer := auth.NewTokenIssuer([]byte("test-secret-32-bytes-minimum!!"), time.Hour)
	authSvc := auth.NewAccountService(st, issuer, nil, auth.Config{BootstrapAdmin: true})
	eventsSvc := events.NewService(st)
	familySvc := family.NewService(st)
	regSvc := registration.NewService(st, familySvc)
	checkSvc := checkin.NewService(st)
	bracketSvc := bracket.NewService(st)
	standingsSvc := standings.NewService(st)
	return NewServer(authSvc, eventsSvc, regSvc, checkSvc, bracketSvc, standingsSvc, ratingsync.NewService(st, bracketSvc, standingsSvc), profile.NewService(st, standingsSvc), familySvc).Handler()
}

func registerToken(t *testing.T, h http.Handler, email, username string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"`+email+`","password":"password123","username":"`+username+`"}`, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %s: got %d; body=%v", email, rec.Code, body)
	}
	tok, _ := body["token"].(string)
	if tok == "" {
		t.Fatal("expected token")
	}
	return tok
}

func ts(t time.Time) string { return t.Format(time.RFC3339) }

func seasonBody(t time.Time) string {
	start := ts(t.Add(-time.Hour))
	end := ts(t.Add(200 * 24 * time.Hour))
	return `{"name":"2026-1","starts_at":"` + start + `","ends_at":"` + end + `"}`
}

func createSeason(t *testing.T, h http.Handler, adminTok string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/seasons", seasonBody(time.Now()), adminTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create season: got %d; body=%v", rec.Code, body)
	}
	id, _ := body["id"].(string)
	if id == "" {
		t.Fatal("season id missing")
	}
	return id
}

func eventBody(seasonID string, status string, url string) string {
	date := ts(time.Now().Add(48 * time.Hour))
	cu := "null"
	if url != "" {
		cu = `"` + url + `"`
	}
	return `{"season_id":"` + seasonID + `","name":"Blaze Cup","date":"` + date +
		`","location":"Bandung","price_idr":50000,"status":"` + status + `","is_rated":true,"challonge_url":` + cu + `}`
}

// AC-R2.1: an admin creates a season and an event (price set, Challonge link
// optional); once open the event shows on the public list.
func TestAC_R2_1_AdminCreatesSeasonEventAppearsPublic(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)

	rec, body := doJSON(t, h, http.MethodPost, "/api/events",
		eventBody(seasonID, "open", "https://challonge.com/blaze"), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	evtID, _ := body["id"].(string)
	if evtID == "" {
		t.Fatal("event id missing")
	}
	if body["challonge_url"] != "https://challonge.com/blaze" {
		t.Fatalf("challonge_url = %v", body["challonge_url"])
	}

	// Public list requires no token.
	rec, list := doJSON(t, h, http.MethodGet, "/api/events", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list events: got %d", rec.Code)
	}
	events, _ := list["events"].([]any)
	found := false
	for _, e := range events {
		if m, ok := e.(map[string]any); ok && m["id"] == evtID {
			found = true
		}
	}
	if !found {
		t.Fatalf("open event not in public list: %v", events)
	}
}

// AC-R2.2: non-admins are forbidden from creating/updating seasons or events.
func TestAC_R2_2_NonAdminForbidden(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	// Player attempts to create a season.
	rec, _ := doJSON(t, h, http.MethodPost, "/api/seasons", seasonBody(time.Now()), player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player create season: got %d, want 403", rec.Code)
	}
	// Player attempts to create an event.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player create event: got %d, want 403", rec.Code)
	}
	// Player attempts to update an event.
	evtID := createEventFor(t, h, admin, seasonID)
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/events/"+evtID, `{"status":"closed"}`, player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player update event: got %d, want 403", rec.Code)
	}
	// Unauthenticated request is 401, not 403.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/seasons", seasonBody(time.Now()), "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon create season: got %d, want 401", rec.Code)
	}
}

// R2.8 (HTTP): an admin edits name, date, price, Challonge link and the season
// the event counts toward. The flow is link-later: create with no link, then
// set it by editing, and the bracket sync/desk add uses it from then on.
func TestR2_8_AdminEditsEventFieldsHTTP(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	first := createSeason(t, h, admin)
	start := ts(time.Now().Add(-time.Hour))
	end := ts(time.Now().Add(200 * 24 * time.Hour))
	rec, secondBody := doJSON(t, h, http.MethodPost, "/api/seasons",
		`{"name":"2026-2","starts_at":"`+start+`","ends_at":"`+end+`"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create second season: got %d; body=%v", rec.Code, secondBody)
	}
	second, _ := secondBody["id"].(string)

	// No Challonge link at creation is valid (R6.2/D56).
	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(first, "draft", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event without link: got %d; body=%v", rec.Code, body)
	}
	evID, _ := body["id"].(string)
	if body["challonge_url"] != nil {
		t.Fatalf("new event link = %v, want nil", body["challonge_url"])
	}

	const link = "https://challonge.com/blaze-edited"
	date := ts(time.Now().Add(72 * time.Hour))
	patch := `{"season_id":"` + second + `","name":"Blaze Cup Edited","date":"` + date +
		`","price_idr":75000,"challonge_url":"` + link + `"}`
	rec, body = doJSON(t, h, http.MethodPatch, "/api/events/"+evID, patch, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit event: got %d; body=%v", rec.Code, body)
	}
	if body["name"] != "Blaze Cup Edited" || body["price_idr"] != float64(75000) ||
		body["season_id"] != second || body["season_name"] != "2026-2" ||
		body["challonge_url"] != link {
		t.Fatalf("edited event body = %v", body)
	}

	// Results freeze the season a synced event counts toward.
	if err := st.RecordMatch(context.Background(), domain.MatchResult{
		SeasonID: second, EventID: evID, Source: "challonge", ExternalID: "m1",
		A: domain.MatchSide{Name: "a"}, B: domain.MatchSide{Name: "b"}, ScoreA: 1,
	}); err != nil {
		t.Fatalf("record match: %v", err)
	}
	rec, body = doJSON(t, h, http.MethodPatch, "/api/events/"+evID,
		`{"season_id":"`+first+`"}`, admin)
	if rec.Code != http.StatusConflict {
		t.Fatalf("move synced event: got %d, want 409; body=%v", rec.Code, body)
	}
}

// AC-R2.4 (HTTP): the join code resolves with no token at all — the QR carries
// the code and nothing else, so the person who scans it has no account — and it
// forgives case and surrounding spaces. An unknown code is a plain 404, and the
// event body carries the code the join link is built from.
func TestAC_R2_4_JoinCodeResolvesPublicly(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)

	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	evtID, _ := body["id"].(string)
	code, _ := body["join_code"].(string)
	if len(code) != 8 {
		t.Fatalf("created event carries join_code %q, want 8 characters", code)
	}

	// No token, and the code as somebody would retype it off a shared image.
	rec, join := doJSON(t, h, http.MethodGet, "/api/join/"+"%20"+strings.ToLower(code)+"%20", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve join code: got %d; body=%v", rec.Code, join)
	}
	ev, _ := join["event"].(map[string]any)
	if ev["id"] != evtID {
		t.Fatalf("resolved event = %v, want %s", ev["id"], evtID)
	}
	if ev["name"] != "Blaze Cup" || ev["join_code"] != code {
		t.Fatalf("join page needs the card's own fields: %v", ev)
	}

	if rec, _ := doJSON(t, h, http.MethodGet, "/api/join/NOSUCHCD", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown code: got %d, want 404", rec.Code)
	}

	// AC-R3.4 — registering through the join link is a normal registration for
	// that event: the page resolves the code to an id and posts it, so a second
	// attempt is the ordinary 409 (no special join path exists to get wrong).
	player := registerToken(t, h, "player@example.com", "blader_one")
	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+evtID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register from the join link: got %d; body=%v", rec.Code, regBody)
	}
	reg := regBody["registration"].(map[string]any)
	if reg["status"] != string(domain.RegStatusRegistered) {
		t.Fatalf("registration from a join link = %v", reg["status"])
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/events/"+evtID+"/register", "", player)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second join: got %d, want 409", rec.Code)
	}
}

func createEventFor(t *testing.T, h http.Handler, adminTok, seasonID string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "draft", ""), adminTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	id, _ := body["id"].(string)
	return id
}

// AC-R2.3 + AC-R3.1 + AC-R3.2: draft events refuse registration; open events
// accept once; a second registration for the same event is 409.
func TestAC_R2_3_And_R3_DraftRefused_OpenAccepted_Duplicate409(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	draftID := createEventFor(t, h, admin, seasonID)

	// Draft -> rejected with a reason (AC-R2.3).
	rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+draftID+"/register", "", player)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("draft register: got %d, want 422; body=%v", rec.Code, body)
	}

	// Open it, then a participant registers (AC-R3.1).
	openID := createEventFor(t, h, admin, seasonID)
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/events/"+openID, `{"status":"open"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("open event: got %d", rec.Code)
	}
	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+openID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register open: got %d; body=%v", rec.Code, regBody)
	}
	regMap, _ := regBody["registration"].(map[string]any)
	if regMap["status"] != string(domain.RegStatusRegistered) {
		t.Fatalf("status = %v, want registered", regMap["status"])
	}
	// The desk QR is on the card from registration onward (D58), because the
	// deck is optional and the code is what starts the desk check.
	if code, _ := regMap["proof_code"].(string); code == "" {
		t.Fatal("proof_code must be visible right after registering")
	}

	// Duplicate registration -> 409 (AC-R3.2).
	rec, body = doJSON(t, h, http.MethodPost, "/api/events/"+openID+"/register", "", player)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate register: got %d, want 409; body=%v", rec.Code, body)
	}
}

// AC-R3.3 (HTTP): the proof code is on the participant's own card from
// registration onward and keeps its value through submission and verification
// (D58) — the desk QR must exist before the admin scans it, and the deck is
// optional so it cannot be the gate.
func TestAC_R3_3_ProofCodeLifecycle(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	openID := createEventFor(t, h, admin, seasonID)
	doJSON(t, h, http.MethodPatch, "/api/events/"+openID, `{"status":"open"}`, admin)

	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+openID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d", rec.Code)
	}
	regMap := regBody["registration"].(map[string]any)
	regID := regMap["id"].(string)

	// List + single both carry the code while the registration is only
	// `registered` (AC-R3.3, D58).
	rec, list := doJSON(t, h, http.MethodGet, "/api/me/registrations", "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %d", rec.Code)
	}
	regs := list["registrations"].([]any)
	first := regs[0].(map[string]any)
	if code, _ := first["proof_code"].(string); code == "" {
		t.Fatal("list must show proof_code from registration onward")
	}

	rec, single := doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("single: got %d", rec.Code)
	}
	singleReg := single["registration"].(map[string]any)
	code, present := singleReg["proof_code"].(string)
	if !present || code == "" {
		t.Fatal("single must show proof_code from registration onward")
	}

	// An unchanged code survives the flow: a deck submission (R4) does not
	// re-issue it, because a player may already be holding the QR.
	ctx := context.Background()
	reg, err := st.GetRegistrationByID(ctx, regID)
	if err != nil {
		t.Fatalf("get reg: %v", err)
	}
	reg.Status = domain.RegStatusSubmitted
	if err := st.UpdateRegistration(ctx, reg); err != nil {
		t.Fatalf("submit deck: %v", err)
	}

	rec, single = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("single after submit: got %d", rec.Code)
	}
	singleReg = single["registration"].(map[string]any)
	if got, _ := singleReg["proof_code"].(string); got != code {
		t.Fatalf("proof_code after submit = %q, want %q", got, code)
	}

	// The admin confirms; the code is unchanged and still visible.
	now := time.Now().UTC()
	reg.Status = domain.RegStatusConfirmed
	reg.ConfirmedAt = &now
	if err := st.UpdateRegistration(ctx, reg); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	rec, single = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("single after confirm: got %d", rec.Code)
	}
	if got, _ := single["registration"].(map[string]any)["proof_code"].(string); got != code {
		t.Fatalf("proof_code after confirm = %q, want %q", got, code)
	}
}

// Admin listing shows drafts (which the public list hides); non-admins 403.
func TestAdminCanListAllEventsIncludingDrafts(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	draftID := createEventFor(t, h, admin, seasonID)

	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/events", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list: got %d", rec.Code)
	}
	events, _ := body["events"].([]any)
	found := false
	for _, e := range events {
		if m, ok := e.(map[string]any); ok && m["id"] == draftID {
			found = true
		}
	}
	if !found {
		t.Fatal("draft event missing from admin list")
	}

	rec, _ = doJSON(t, h, http.MethodGet, "/api/admin/events", "", player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player admin list: got %d, want 403", rec.Code)
	}
}

// D17 (HTTP): an event's deck_size round-trips — default 1G when omitted, set
// at create, and changeable via PATCH (0 in a PATCH means "keep existing").
func TestDeckSizeHTTP_EventCreateAndUpdate(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)

	// Created without deck_size → 1G.
	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	if deck := body["deck_size"]; deck != float64(1) {
		t.Fatalf("default deck_size = %v, want 1", deck)
	}
	evtID, _ := body["id"].(string)

	// PATCH 3G.
	rec, body = doJSON(t, h, http.MethodPatch, "/api/events/"+evtID, `{"deck_size":3}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch deck: got %d; body=%v", rec.Code, body)
	}
	if deck := body["deck_size"]; deck != float64(3) {
		t.Fatalf("patched deck_size = %v, want 3", deck)
	}

	// PATCH with deck_size 0 keeps the existing 3G format.
	rec, body = doJSON(t, h, http.MethodPatch, "/api/events/"+evtID, `{"name":"Renamed"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch name: got %d", rec.Code)
	}
	if deck := body["deck_size"]; deck != float64(3) {
		t.Fatalf("deck_size after no-op patch = %v, want 3 kept", deck)
	}
}

// D36: a POST that omits is_rated comes back rated, so an API-created event
// shows as "rated" on the public list rather than "friendly".
func TestCreateEventDefaultsToRated(t *testing.T) {
	h, _ := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	seasonID := createSeason(t, h, adminTok)

	body := `{"season_id":"` + seasonID + `","name":"Blaze Cup","date":"` +
		ts(time.Now().Add(48*time.Hour)) + `","price_idr":0,"status":"open"}`
	rec, out := doJSON(t, h, http.MethodPost, "/api/events", body, adminTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, out)
	}
	if out["is_rated"] != true {
		t.Errorf("is_rated = %v, want true when the field is omitted", out["is_rated"])
	}
}

// D94 — the desk's event card carries live sign-up counts. Cancelled rows are
// excluded, accepted covers both confirmed and in-bracket players, and late is
// a subset rather than a fourth bucket.
func TestD94_AdminEventListCarriesRegistrationCounts(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)

	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	eventID, _ := body["id"].(string)

	type signup struct {
		username string
		mutate   func(*domain.Registration)
	}
	signups := []signup{
		{username: "registered"},
		{username: "submitted", mutate: func(r *domain.Registration) {
			r.Status = domain.RegStatusSubmitted
		}},
		{username: "accepted", mutate: func(r *domain.Registration) {
			r.Status = domain.RegStatusConfirmed
			r.CheckinMark = domain.MarkVerified
			now := time.Now()
			r.ConfirmedAt = &now
		}},
		{username: "inbracket", mutate: func(r *domain.Registration) {
			r.Status = domain.RegStatusAddedToBracket
			r.CheckinMark = domain.MarkArrivingLate
			r.ChallongeParticipantID = "44"
			now := time.Now()
			r.ConfirmedAt = &now
		}},
		{username: "cancelled", mutate: func(r *domain.Registration) {
			r.Status = domain.RegStatusCancelled
		}},
	}
	for _, s := range signups {
		tok := registerToken(t, h, s.username+"@example.com", s.username)
		if rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", "", tok); rec.Code != http.StatusCreated {
			t.Fatalf("register %s: got %d; body=%v", s.username, rec.Code, body)
		}
	}

	ctx := context.Background()
	regs, err := st.ListRegistrationsByEvent(ctx, eventID)
	if err != nil {
		t.Fatalf("list registrations: %v", err)
	}
	if len(regs) != len(signups) {
		t.Fatalf("registrations = %d, want %d", len(regs), len(signups))
	}
	for i := range regs {
		u, err := st.GetUserByID(ctx, regs[i].UserID)
		if err != nil {
			t.Fatalf("user %s: %v", regs[i].UserID, err)
		}
		for _, s := range signups {
			if s.username == u.Username && s.mutate != nil {
				s.mutate(&regs[i])
				if err := st.UpdateRegistration(ctx, regs[i]); err != nil {
					t.Fatalf("update %s: %v", s.username, err)
				}
			}
		}
	}

	// The public event row must not grow registration counts.
	rec, body = doJSON(t, h, http.MethodGet, "/api/events", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("public events: got %d; body=%v", rec.Code, body)
	}
	if publicEvents, _ := body["events"].([]any); len(publicEvents) > 0 {
		if ev, _ := publicEvents[0].(map[string]any); ev["id"] == eventID {
			if _, leaked := ev["registration_counts"]; leaked {
				t.Fatalf("public event leaked registration_counts: %v", ev)
			}
		}
	}

	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin events: got %d; body=%v", rec.Code, body)
	}
	events, _ := body["events"].([]any)
	for _, raw := range events {
		ev, _ := raw.(map[string]any)
		if ev["id"] != eventID {
			continue
		}
		counts, _ := ev["registration_counts"].(map[string]any)
		if counts == nil {
			t.Fatalf("event has no registration_counts: %v", ev)
		}
		want := map[string]float64{
			"registered": 4, "accepted": 2, "in_bracket": 1, "late": 1,
		}
		for key, n := range want {
			if counts[key] != n {
				t.Errorf("%s = %v, want %v", key, counts[key], n)
			}
		}
		return
	}
	t.Fatal("event missing from admin list")
}
