package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/auth"
	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/events"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/profile"
	"github.com/mahdiwafi/beytenzorg/backend/internal/ratingsync"
	"github.com/mahdiwafi/beytenzorg/backend/internal/registration"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// fakeR6API is a Challonge double for the R6 HTTP tests.
type fakeR6API struct {
	createTour bracket.Tournament
	createErr  error
	createIn   []bracket.CreateTournamentInput

	resolveTour bracket.Tournament
	resolveErr  error
	resolveSlug string

	addID  int64
	addErr error
	addIn  []bracket.AddParticipantInput

	participants []bracket.Participant
	matches      []bracket.Match
}

func (f *fakeR6API) ListParticipants(_ context.Context, _ string) ([]bracket.Participant, error) {
	return f.participants, nil
}

func (f *fakeR6API) ListMatches(_ context.Context, _ string) ([]bracket.Match, error) {
	return f.matches, nil
}

func (f *fakeR6API) CreateTournament(_ context.Context, in bracket.CreateTournamentInput) (bracket.Tournament, error) {
	f.createIn = append(f.createIn, in)
	return f.createTour, f.createErr
}

func (f *fakeR6API) ResolveTournament(_ context.Context, slug string) (bracket.Tournament, error) {
	f.resolveSlug = slug
	return f.resolveTour, f.resolveErr
}

func (f *fakeR6API) AddParticipant(_ context.Context, _ string, in bracket.AddParticipantInput) (int64, error) {
	f.addIn = append(f.addIn, in)
	return f.addID, f.addErr
}

// newR6App builds a test server whose bracket service uses the given fake.
func newR6App(t *testing.T, fake *fakeR6API) (http.Handler, *store.MemoryStore, *fakeR6API) {
	t.Helper()
	st := store.NewMemoryStore()
	issuer := auth.NewTokenIssuer([]byte("test-secret-32-bytes-minimum!!"), time.Hour)
	authSvc := auth.NewAccountService(st, issuer, nil, auth.Config{BootstrapAdmin: true})
	eventsSvc := events.NewService(st)
	regSvc := registration.NewService(st)
	checkSvc := checkin.NewService(st)
	bracketSvc := bracket.NewService(st, bracket.WithAPI(fake), bracket.WithLogf(func(string, ...any) {}))
	standingsSvc := standings.NewService(st)
	return NewServer(authSvc, eventsSvc, regSvc, checkSvc, bracketSvc, standingsSvc, ratingsync.NewService(st, bracketSvc, standingsSvc), profile.NewService(st, standingsSvc)).Handler(), st, fake
}

// seedR6Flow creates an open event (with an optional Challonge link), registers
// a participant, declares one bey (1G) and uploads the deck photo, then the
// admin confirms. Returns admin token, player token, event id, registration id.
func seedR6Flow(t *testing.T, h http.Handler, st *store.MemoryStore, link string) (admin, player, evID, regID string) {
	t.Helper()
	seedAPICatalog(t, st)
	admin = registerToken(t, h, "admin@example.com", "theadmin")
	player = registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", link), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	evID, _ = body["id"].(string)

	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+evID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d; body=%v", rec.Code, regBody)
	}
	regMap, _ := regBody["registration"].(map[string]any)
	regID, _ = regMap["id"].(string)

	blade, ratchet, bit := apiParts(t, st)
	rec, _ = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, blade, ratchet, bit)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit bey: got %d", rec.Code)
	}
	rec, _ = doDeckPhotoUpload(t, h, "/api/registrations/"+regID+"/deck-photo", player, pngBytes())
	if rec.Code != http.StatusOK {
		t.Fatalf("upload deck photo: got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm: got %d", rec.Code)
	}
	return admin, player, evID, regID
}

// AC-R6.1 (HTTP): a confirmed registration on an event with an existing Stage 1
// link is added by email + username; participant id stored; status becomes
// added_to_bracket.
func TestAC_R6_1_AddToBracket_ExistingLinkHTTP(t *testing.T) {
	const link = "https://challonge.com/blaze-cup-s1"
	fake := &fakeR6API{
		resolveTour: bracket.Tournament{ID: "77", URL: link},
		addID:       501,
	}
	h, st, _ := newR6App(t, fake)
	admin, player, _, regID := seedR6Flow(t, h, st, link)

	// Non-admin cannot add (R6 is an admin action).
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/add-to-bracket", "", player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player add: got %d, want 403; body=%v", rec.Code, body)
	}

	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/add-to-bracket", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("add to bracket: got %d; body=%v", rec.Code, body)
	}
	r := body["registration"].(map[string]any)
	if r["status"] != string(domain.RegStatusAddedToBracket) {
		t.Fatalf("status = %v, want added_to_bracket", r["status"])
	}
	if r["challonge_participant_id"] != "501" {
		t.Fatalf("participant id = %v, want 501", r["challonge_participant_id"])
	}

	// The admin detail reflects the new status and the bracket link is stored.
	rec, detail := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+regID, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: got %d", rec.Code)
	}
	d := detail["registration"].(map[string]any)
	if d["status"] != string(domain.RegStatusAddedToBracket) {
		t.Fatalf("detail status = %v", d["status"])
	}
	ev := d["event"].(map[string]any)
	if ev["challonge_url"] != link {
		t.Fatalf("event challonge_url = %v, want %s", ev["challonge_url"], link)
	}
	if fake.resolveSlug != "blaze-cup-s1" {
		t.Fatalf("resolved slug = %q, want blaze-cup-s1", fake.resolveSlug)
	}
	if len(fake.addIn) != 1 || fake.addIn[0].Email != "player@example.com" || fake.addIn[0].Name != "blader_one" {
		t.Fatalf("participant input = %+v", fake.addIn)
	}
}

// AC-R6.2 (HTTP): an event with no bracket gets a round-robin Stage 1 bracket
// auto-created and linked before the participant is added.
func TestAC_R6_2_AutoCreate_Stage1HTTP(t *testing.T) {
	fake := &fakeR6API{
		createTour: bracket.Tournament{ID: "99", URL: "https://challonge.com/blaze-cup-abcdef12-s1"},
		addID:      601,
	}
	h, st, _ := newR6App(t, fake)
	admin, _, evID, regID := seedR6Flow(t, h, st, "")

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/add-to-bracket", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("add to bracket: got %d; body=%v", rec.Code, body)
	}
	if body["registration"].(map[string]any)["status"] != string(domain.RegStatusAddedToBracket) {
		t.Fatalf("status = %v", body["registration"])
	}
	if len(fake.createIn) != 1 {
		t.Fatalf("create called %d times, want 1", len(fake.createIn))
	}
	in := fake.createIn[0]
	if in.Name != "Blaze Cup · Groups → Double Elim" {
		t.Fatalf("auto-create input wrong: %+v", in)
	}

	// The event now carries the auto-created bracket link.
	ev, err := st.GetEvent(context.Background(), evID)
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if ev.ChallongeTournamentID != "99" || ev.ChallongeURL == nil || *ev.ChallongeURL == "" {
		t.Fatalf("event bracket not stored: %+v", ev)
	}
}

// AC-R6.3 (HTTP): Challonge failures return a clear 502 and the registration
// stays confirmed (retryable); a retry succeeds.
func TestAC_R6_3_ChallongeDownHTTP(t *testing.T) {
	fake := &fakeR6API{createErr: fmt.Errorf("Challonge 503: %w", domain.ErrChallonge)}
	h, st, _ := newR6App(t, fake)
	admin, _, _, regID := seedR6Flow(t, h, st, "")

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/add-to-bracket", "", admin)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("add when Challonge down: got %d, want 502; body=%v", rec.Code, body)
	}
	if errMsg, _ := body["error"].(string); errMsg == "" {
		t.Fatal("expected a clear error message")
	}
	reg, err := st.GetRegistrationByID(context.Background(), regID)
	if err != nil {
		t.Fatalf("get registration: %v", err)
	}
	if reg.Status != domain.RegStatusConfirmed {
		t.Fatalf("status after failed add = %s, want confirmed (retryable)", reg.Status)
	}

	// Retry once Challonge is reachable again.
	fake.createErr = nil
	fake.createTour = bracket.Tournament{ID: "123", URL: "https://challonge.com/blaze-cup-abcdef12-s1"}
	fake.addID = 777
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/add-to-bracket", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry add: got %d; body=%v", rec.Code, body)
	}
	if body["registration"].(map[string]any)["status"] != string(domain.RegStatusAddedToBracket) {
		t.Fatalf("status after retry = %v", body["registration"])
	}
}

// Adding a registration that is not confirmed yet is refused (422).
func TestAddToBracket_BeforeConfirmHTTP(t *testing.T) {
	fake := &fakeR6API{}
	h, st, _ := newR6App(t, fake)
	seedAPICatalog(t, st)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)
	evID := createEventFor(t, h, admin, seasonID)
	doJSON(t, h, http.MethodPatch, "/api/events/"+evID, `{"status":"open"}`, admin)
	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+evID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d", rec.Code)
	}
	regID := regBody["registration"].(map[string]any)["id"].(string)

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/add-to-bracket", "", admin)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("add unconfirmed: got %d, want 422; body=%v", rec.Code, body)
	}
	if len(fake.addIn) != 0 && len(fake.createIn) != 0 {
		t.Fatal("no Challonge calls should happen for an unconfirmed registration")
	}
}

// Event-card sync (HTTP): the admin action creates the Stage 1 bracket when
// the event has none and adds the confirmed registration; a non-admin is 403.
func TestEventSync_CreatesBracketAndAddsConfirmedHTTP(t *testing.T) {
	fake := &fakeR6API{
		createTour: bracket.Tournament{ID: "99", URL: "https://challonge.com/blaze-cup-abcdef12-s1"},
		addID:      601,
	}
	h, st, _ := newR6App(t, fake)
	admin, player, evID, regID := seedR6Flow(t, h, st, "")

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/events/"+evID+"/sync-to-bracket", "", player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player sync: got %d, want 403; body=%v", rec.Code, body)
	}

	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/events/"+evID+"/sync-to-bracket", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync: got %d; body=%v", rec.Code, body)
	}
	if body["created_bracket"] != true || body["added"] != float64(1) ||
		body["already_added"] != float64(0) || body["not_confirmed"] != float64(0) {
		t.Fatalf("sync body = %v", body)
	}
	if url, _ := body["bracket_url"].(string); url != "https://challonge.com/blaze-cup-abcdef12-s1" {
		t.Fatalf("bracket_url = %v", body["bracket_url"])
	}
	reg, err := st.GetRegistrationByID(context.Background(), regID)
	if err != nil {
		t.Fatalf("get reg: %v", err)
	}
	if reg.Status != domain.RegStatusAddedToBracket || reg.ChallongeParticipantID != "601" {
		t.Fatalf("confirmed reg not added: %+v", reg)
	}
}

// Event-card sync (HTTP, AC-R6.3): Challonge down at bracket creation -> clear
// 502 and the registration stays confirmed; a retry succeeds.
func TestEventSync_ChallongeDownHTTP(t *testing.T) {
	fake := &fakeR6API{createErr: fmt.Errorf("Challonge 503: %w", domain.ErrChallonge)}
	h, st, _ := newR6App(t, fake)
	admin, _, evID, regID := seedR6Flow(t, h, st, "")

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/events/"+evID+"/sync-to-bracket", "", admin)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("sync when Challonge down: got %d, want 502; body=%v", rec.Code, body)
	}
	reg, err := st.GetRegistrationByID(context.Background(), regID)
	if err != nil {
		t.Fatalf("get reg: %v", err)
	}
	if reg.Status != domain.RegStatusConfirmed {
		t.Fatalf("status after failed sync = %s, want confirmed (retryable)", reg.Status)
	}

	fake.createErr = nil
	fake.createTour = bracket.Tournament{ID: "123", URL: "https://challonge.com/blaze-cup-abcdef12-s1"}
	fake.addID = 777
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/events/"+evID+"/sync-to-bracket", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry sync: got %d; body=%v", rec.Code, body)
	}
	if body["created_bracket"] != true || body["added"] != float64(1) {
		t.Fatalf("retry sync body = %v", body)
	}
}

// AC-R6.6 (HTTP): any signed-in user can GET the event's matches — both stages
// resolved with names. No auth -> 401; unknown event -> 404.
func TestEventMatches_ListAllHTTP(t *testing.T) {
	g1, g2 := int64(1), int64(2)
	fake := &fakeR6API{
		participants: []bracket.Participant{
			{ID: 1, Name: "alice", GroupID: &g1}, {ID: 2, Name: "bob", GroupID: &g1},
			{ID: 3, Name: "carol", GroupID: &g2}, {ID: 4, Name: "dave", GroupID: &g2},
		},
		matches: []bracket.Match{
			{ID: "1", Round: 1, Identifier: "A", State: "complete", Scores: "4 - 1",
				Player1ID: i64p(1), Player2ID: i64p(2), WinnerID: i64p(1)},
			{ID: "2", Round: 1, Identifier: "B", State: "complete", Scores: "3 - 2",
				Player1ID: i64p(3), Player2ID: i64p(4), WinnerID: i64p(3)},
			{ID: "3", Round: 1, Identifier: "A", State: "complete", Scores: "5 - 4",
				Player1ID: i64p(1), Player2ID: i64p(3), WinnerID: i64p(3)},
		},
	}
	h, st, _ := newR6App(t, fake)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	url := "https://challonge.com/twostage"
	ev, err := st.CreateEvent(context.Background(), domain.Event{
		ID: "ev-matches", SeasonID: seasonID, Name: "Two Stage Cup",
		Date: time.Now().Add(48 * time.Hour), Status: domain.EventStatusOpen,
		DeckSize: 1, IsRated: true, ChallongeURL: &url, ChallongeTournamentID: "99",
	})
	if err != nil {
		t.Fatalf("seed event: %v", err)
	}

	// Any signed-in user (not just admin) may read public match results.
	rec, body := doJSON(t, h, http.MethodGet, "/api/events/"+ev.ID+"/matches", "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("matches: got %d; body=%v", rec.Code, body)
	}
	if body["bracket_url"] != url {
		t.Fatalf("bracket_url = %v", body["bracket_url"])
	}
	if body["group_total"] != float64(2) || body["bracket_total"] != float64(1) {
		t.Fatalf("totals = %v/%v", body["group_total"], body["bracket_total"])
	}
	ms, _ := body["matches"].([]any)
	if len(ms) != 3 {
		t.Fatalf("matches = %v", body["matches"])
	}
	first := ms[0].(map[string]any)
	if first["stage"] != "group" {
		t.Fatalf("first stage = %v", first["stage"])
	}
	p1 := first["player1"].(map[string]any)
	if p1["name"] != "alice" || first["winner"] != "player1" || first["scores"] != "4 - 1" {
		t.Fatalf("first match = %v", first)
	}

	// Unauthenticated and unknown-event paths.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/events/"+ev.ID+"/matches", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no auth: got %d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/events/nope/matches", "", player)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown event: got %d, want 404", rec.Code)
	}
}

// i64p returns a pointer to n (test helper for match player/winner ids).
func i64p(n int64) *int64 { return &n }
