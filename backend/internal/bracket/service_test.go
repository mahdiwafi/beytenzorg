package bracket

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// fakeAPI is an in-memory Challonge double for the R6 service tests.
type fakeAPI struct {
	createTour Tournament
	createErr  error
	createIn   []CreateTournamentInput

	resolveTour Tournament
	resolveErr  error
	resolveSlug string
	resolveN    int

	addID  int64
	addErr error
	addIn  []AddParticipantInput

	participants   []Participant
	participantN   int
	participantErr error

	matches    []Match
	matchesErr error
	matchesN   int
}

func (f *fakeAPI) CreateTournament(_ context.Context, in CreateTournamentInput) (Tournament, error) {
	f.createIn = append(f.createIn, in)
	return f.createTour, f.createErr
}

func (f *fakeAPI) ResolveTournament(_ context.Context, slug string) (Tournament, error) {
	f.resolveSlug = slug
	f.resolveN++
	return f.resolveTour, f.resolveErr
}

func (f *fakeAPI) AddParticipant(_ context.Context, _ string, in AddParticipantInput) (int64, error) {
	f.addIn = append(f.addIn, in)
	return f.addID, f.addErr
}

func (f *fakeAPI) ListParticipants(_ context.Context, _ string) ([]Participant, error) {
	f.participantN++
	return f.participants, f.participantErr
}

func (f *fakeAPI) ListMatches(_ context.Context, _ string) ([]Match, error) {
	f.matchesN++
	return f.matches, f.matchesErr
}

// seedFixture writes a season, a user and their confirmed registration for an
// event (optionally with a pre-existing Challonge Stage 1 link) into the store.
func seedFixture(t *testing.T, st store.Store, withLink bool) (regID string, user domain.User) {
	t.Helper()
	ctx := context.Background()

	sn, err := st.CreateSeason(ctx, domain.Season{
		ID: id.New(), Name: "2026-1",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}
	ev := domain.Event{
		ID: id.New(), SeasonID: sn.ID, Name: "Blaze Cup", Date: time.Now().Add(48 * time.Hour),
		Status: domain.EventStatusOpen, DeckSize: 1, IsRated: true,
	}
	if withLink {
		u := "https://challonge.com/blaze-cup-s1"
		ev.ChallongeURL = &u
	}
	if _, err := st.CreateEvent(ctx, ev); err != nil {
		t.Fatalf("create event: %v", err)
	}

	user = domain.User{
		ID: id.New(), Email: "blader@example.com", Username: "blader_one", Role: domain.RoleParticipant,
	}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	reg, err := st.CreateRegistration(ctx, domain.Registration{
		ID: id.New(), EventID: ev.ID, UserID: user.ID,
		Status: domain.RegStatusConfirmed, ProofCode: "ABC123", CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatalf("create registration: %v", err)
	}
	return reg.ID, user
}

func newSvc(t *testing.T, st store.Store, f *fakeAPI) *Service {
	t.Helper()
	return NewService(st, WithAPI(f), WithLogf(func(string, ...any) {}))
}

// AC-R6.1: a confirmed registration on an event with an existing Stage 1 link
// is added by email + username; the Challonge participant id is stored and the
// status becomes added_to_bracket.
func TestAC_R6_1_AddWithExistingStage1Link(t *testing.T) {
	st := store.NewMemoryStore()
	regID, user := seedFixture(t, st, true)
	f := &fakeAPI{
		resolveTour: Tournament{ID: "77", URL: "https://challonge.com/blaze-cup-s1"},
		addID:       501,
	}
	svc := newSvc(t, st, f)

	reg, err := svc.AddToBracket(context.Background(), regID)
	if err != nil {
		t.Fatalf("add to bracket: %v", err)
	}
	if reg.Status != domain.RegStatusAddedToBracket {
		t.Fatalf("status = %s, want added_to_bracket", reg.Status)
	}
	if reg.ChallongeParticipantID != "501" {
		t.Fatalf("challonge participant id = %q, want 501", reg.ChallongeParticipantID)
	}
	if f.resolveN != 1 {
		t.Fatalf("resolve called %d times, want 1", f.resolveN)
	}
	if f.resolveSlug != "blaze-cup-s1" {
		t.Fatalf("resolved slug %q, want blaze-cup-s1", f.resolveSlug)
	}
	if len(f.addIn) != 1 || f.addIn[0].Name != user.Username || f.addIn[0].Email != user.Email {
		t.Fatalf("participant input = %+v, want username+email of %s", f.addIn, user.Username)
	}
	// The resolved Challonge id is persisted on the event.
	ev, err := st.GetEvent(context.Background(), reg.EventID)
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if ev.ChallongeTournamentID != "77" {
		t.Fatalf("event tournament id = %q, want 77", ev.ChallongeTournamentID)
	}
}

// AC-R6.2: an event without a Stage 1 bracket gets a round-robin bracket
// auto-created and linked before the participant is added.
func TestAC_R6_2_AutoCreateStage1Bracket(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, false)
	f := &fakeAPI{
		createTour: Tournament{ID: "99", URL: "https://challonge.com/blaze-cup-12345678-s1"},
		addID:      601,
	}
	svc := newSvc(t, st, f)

	reg, err := svc.AddToBracket(context.Background(), regID)
	if err != nil {
		t.Fatalf("add to bracket: %v", err)
	}
	if reg.Status != domain.RegStatusAddedToBracket {
		t.Fatalf("status = %s, want added_to_bracket", reg.Status)
	}
	if len(f.createIn) != 1 {
		t.Fatalf("create called %d times, want 1", len(f.createIn))
	}
	in := f.createIn[0]
	if in.Name != "Blaze Cup · Groups → Double Elim" {
		t.Fatalf("create input name = %q, want event name + two-stage suffix", in.Name)
	}
	if len(f.addIn) != 1 {
		t.Fatalf("participant added %d times, want 1", len(f.addIn))
	}
	ev, err := st.GetEvent(context.Background(), reg.EventID)
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if ev.ChallongeTournamentID != "99" {
		t.Fatalf("event tournament id = %q, want 99", ev.ChallongeTournamentID)
	}
	if ev.ChallongeURL == nil || *ev.ChallongeURL == "" {
		t.Fatal("auto-created bracket url was not stored on the event")
	}
}

// AC-R6.3: when Challonge errors, the API error is clear and the registration
// stays confirmed so the admin can retry successfully afterwards.
func TestAC_R6_3_ChallongeDownStaysConfirmedThenRetrySucceeds(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, false)
	f := &fakeAPI{createErr: errors.New("Challonge 503: rate limited")}
	svc := newSvc(t, st, f)

	_, err := svc.AddToBracket(context.Background(), regID)
	if err == nil {
		t.Fatal("expected an error when Challonge is down")
	}
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want a domain.ErrChallonge", err)
	}
	reg, gerr := st.GetRegistrationByID(context.Background(), regID)
	if gerr != nil {
		t.Fatalf("get registration: %v", gerr)
	}
	if reg.Status != domain.RegStatusConfirmed {
		t.Fatalf("status after failed add = %s, want confirmed (retryable)", reg.Status)
	}

	// Simulate the admin retrying once Challonge is back.
	f.createErr = nil
	f.createTour = Tournament{ID: "123", URL: "https://challonge.com/blaze-cup-12345678-s1"}
	f.addID = 777
	if _, err := svc.AddToBracket(context.Background(), regID); err != nil {
		t.Fatalf("retry add to bracket: %v", err)
	}
	reg, _ = st.GetRegistrationByID(context.Background(), regID)
	if reg.Status != domain.RegStatusAddedToBracket {
		t.Fatalf("status after retry = %s, want added_to_bracket", reg.Status)
	}
}

func TestAddToBracket_RequiresConfirmed(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	// Knock the registration back to `submitted`.
	reg, _ := st.GetRegistrationByID(context.Background(), regID)
	reg.Status = domain.RegStatusSubmitted
	if err := st.UpdateRegistration(context.Background(), reg); err != nil {
		t.Fatalf("update registration: %v", err)
	}
	svc := newSvc(t, st, &fakeAPI{})

	if _, err := svc.AddToBracket(context.Background(), regID); !errors.Is(err, domain.ErrNotConfirmed) {
		t.Fatalf("error = %v, want ErrNotConfirmed", err)
	}
}

func TestAddToBracket_AlreadyInBracket(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	reg, _ := st.GetRegistrationByID(context.Background(), regID)
	reg.Status = domain.RegStatusAddedToBracket
	reg.ChallongeParticipantID = "42"
	if err := st.UpdateRegistration(context.Background(), reg); err != nil {
		t.Fatalf("update registration: %v", err)
	}
	svc := newSvc(t, st, &fakeAPI{})

	if _, err := svc.AddToBracket(context.Background(), regID); !errors.Is(err, domain.ErrAlreadyInBracket) {
		t.Fatalf("error = %v, want ErrAlreadyInBracket", err)
	}
}

// seedSyncEvent writes an event (optionally already linked to a Challonge
// bracket id + url) with three registrations: two confirmed, one still
// registered (never confirmed).
func seedSyncEvent(t *testing.T, st store.Store, bracketID string) (eventID string, confirmed []domain.Registration, pending domain.Registration) {
	t.Helper()
	ctx := context.Background()
	sn, err := st.CreateSeason(ctx, domain.Season{
		ID: id.New(), Name: "2026-sync",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("season: %v", err)
	}
	ev := domain.Event{
		ID: id.New(), SeasonID: sn.ID, Name: "Sync Cup", Date: time.Now().Add(48 * time.Hour),
		Status: domain.EventStatusOpen, DeckSize: 1, IsRated: true,
	}
	if bracketID != "" {
		u := "https://challonge.com/existing"
		ev.ChallongeURL = &u
		ev.ChallongeTournamentID = bracketID
	}
	if _, err := st.CreateEvent(ctx, ev); err != nil {
		t.Fatalf("event: %v", err)
	}
	mk := func(email, username string, status domain.RegistrationStatus) domain.Registration {
		u := domain.User{ID: id.New(), Email: email, Username: username, Role: domain.RoleParticipant}
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatalf("user: %v", err)
		}
		reg := domain.Registration{
			ID: id.New(), EventID: ev.ID, UserID: u.ID, Status: status,
			ProofCode: "P" + username, CreatedAt: time.Now(),
		}
		if status == domain.RegStatusConfirmed {
			c := time.Now()
			reg.ConfirmedAt = &c
		}
		if _, err := st.CreateRegistration(ctx, reg); err != nil {
			t.Fatalf("registration: %v", err)
		}
		return reg
	}
	confirmed = []domain.Registration{
		mk("s1@example.com", "sync_one", domain.RegStatusConfirmed),
		mk("s2@example.com", "sync_two", domain.RegStatusConfirmed),
	}
	pending = mk("s3@example.com", "sync_three", domain.RegStatusRegistered)
	return ev.ID, confirmed, pending
}

// Event-card sync: no bracket yet -> one is auto-created and only the two
// confirmed registrations are added (the registered-only one is skipped).
func TestSyncConfirmedToBracket_CreatesBracketAddsOnlyConfirmed(t *testing.T) {
	st := store.NewMemoryStore()
	evID, confirmed, pending := seedSyncEvent(t, st, "")
	f := &fakeAPI{createTour: Tournament{ID: "99", URL: "https://challonge.com/abc"}, addID: 701}
	svc := newSvc(t, st, f)

	stats, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !stats.CreatedBracket || stats.Added != 2 || stats.NotConfirmed != 1 ||
		stats.AlreadyAdded != 0 || len(stats.Failures) != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.BracketURL != "https://challonge.com/abc" {
		t.Fatalf("bracket url = %q", stats.BracketURL)
	}
	for _, reg := range confirmed {
		got, err := st.GetRegistrationByID(context.Background(), reg.ID)
		if err != nil {
			t.Fatalf("get reg: %v", err)
		}
		if got.Status != domain.RegStatusAddedToBracket || got.ChallongeParticipantID != "701" {
			t.Fatalf("confirmed reg not added: %+v", got)
		}
	}
	p, _ := st.GetRegistrationByID(context.Background(), pending.ID)
	if p.Status != domain.RegStatusRegistered {
		t.Fatalf("unconfirmed reg changed: %+v", p)
	}
	ev, _ := st.GetEvent(context.Background(), evID)
	if ev.ChallongeTournamentID != "99" {
		t.Fatalf("event tournament id = %q, want 99", ev.ChallongeTournamentID)
	}
	// MemoryStore lists registrations by event in map order, so only the set
	// (not the order) of added participants is asserted here.
	if len(f.addIn) != 2 {
		t.Fatalf("participants added = %+v, want the two confirmed ones", f.addIn)
	}
	added := map[string]bool{}
	for _, in := range f.addIn {
		added[in.Name] = true
	}
	if !added["sync_one"] || !added["sync_two"] {
		t.Fatalf("participants added = %+v, want sync_one + sync_two", f.addIn)
	}
}

// Idempotency: an event that already has a bracket uses it (no create), and a
// registration already added_to_bracket is skipped.
func TestSyncConfirmedToBracket_IdempotentSkipsAlreadyAdded(t *testing.T) {
	st := store.NewMemoryStore()
	evID, confirmed, _ := seedSyncEvent(t, st, "55")
	first := confirmed[0]
	first.Status = domain.RegStatusAddedToBracket
	first.ChallongeParticipantID = "100"
	if err := st.UpdateRegistration(context.Background(), first); err != nil {
		t.Fatalf("mark already added: %v", err)
	}
	f := &fakeAPI{addID: 701}
	svc := newSvc(t, st, f)

	stats, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.CreatedBracket || stats.Added != 1 || stats.AlreadyAdded != 1 || stats.NotConfirmed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.BracketURL != "https://challonge.com/existing" {
		t.Fatalf("bracket url = %q", stats.BracketURL)
	}
	if len(f.createIn) != 0 {
		t.Fatalf("must not auto-create when a bracket is already linked: %+v", f.createIn)
	}
	if len(f.addIn) != 1 || f.addIn[0].Name != "sync_two" {
		t.Fatalf("added participants = %+v", f.addIn)
	}
}

// AC-R6.3 for the event action: when Challonge is down the sync errors clearly
// and confirmed registrations stay confirmed (retryable); a retry succeeds and
// reuses the bracket created by the failed first attempt.
func TestSyncConfirmedToBracket_ChallongeDownReturnsErrAndRetrySucceeds(t *testing.T) {
	st := store.NewMemoryStore()
	evID, confirmed, _ := seedSyncEvent(t, st, "")
	f := &fakeAPI{
		createTour: Tournament{ID: "99", URL: "https://challonge.com/abc"},
		addErr:     errors.New("Challonge 503: down"),
	}
	svc := newSvc(t, st, f)

	_, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err == nil {
		t.Fatal("expected an error when Challonge is down")
	}
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want domain.ErrChallonge", err)
	}
	reg, _ := st.GetRegistrationByID(context.Background(), confirmed[0].ID)
	if reg.Status != domain.RegStatusConfirmed {
		t.Fatalf("confirmed reg changed after failed sync: %+v", reg)
	}
	ev, _ := st.GetEvent(context.Background(), evID)
	if ev.ChallongeTournamentID != "99" {
		t.Fatalf("auto-created bracket id should persist across the retry: %q", ev.ChallongeTournamentID)
	}

	f.addErr = nil
	f.addID = 702
	stats, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err != nil {
		t.Fatalf("retry sync: %v", err)
	}
	if stats.CreatedBracket || stats.Added != 2 {
		t.Fatalf("retry stats = %+v", stats)
	}
}

func i64p(n int64) *int64 { return &n }

// seedBracketEvent writes an event already linked to a Challonge tournament.
func seedBracketEvent(t *testing.T, st store.Store, tournamentID string) string {
	t.Helper()
	ctx := context.Background()
	sn, err := st.CreateSeason(ctx, domain.Season{
		ID: id.New(), Name: "2026-matches",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("season: %v", err)
	}
	ev := domain.Event{
		ID: id.New(), SeasonID: sn.ID, Name: "Two Stage Cup",
		Date: time.Now().Add(48 * time.Hour), Status: domain.EventStatusOpen,
		DeckSize: 1, IsRated: true, ChallongeTournamentID: tournamentID,
	}
	if tournamentID != "" {
		u := "https://challonge.com/twostage"
		ev.ChallongeURL = &u
	}
	if _, err := st.CreateEvent(ctx, ev); err != nil {
		t.Fatalf("event: %v", err)
	}
	return ev.ID
}

// AC-R6.6: every match of a two-stage bracket is returned — group-stage and
// final-stage — resolved with names and labelled, nothing silently dropped.
func TestAC_R6_6_ListEventMatchesClassifiesStages(t *testing.T) {
	st := store.NewMemoryStore()
	evID := seedBracketEvent(t, st, "99")
	g1, g2 := int64(1), int64(2)
	f := &fakeAPI{
		participants: []Participant{
			{ID: 1, Name: "alice", GroupID: &g1}, {ID: 2, Name: "bob", GroupID: &g1},
			{ID: 3, Name: "carol", GroupID: &g2}, {ID: 4, Name: "dave", GroupID: &g2},
		},
		matches: []Match{
			{ID: "1", Round: 1, Identifier: "A", State: "complete", Scores: "4 - 1",
				Player1ID: i64p(1), Player2ID: i64p(2), WinnerID: i64p(1)},
			{ID: "2", Round: 1, Identifier: "B", State: "complete", Scores: "3 - 2",
				Player1ID: i64p(3), Player2ID: i64p(4), WinnerID: i64p(3)},
			{ID: "3", Round: 1, Identifier: "A", State: "complete", Scores: "5 - 4",
				Player1ID: i64p(1), Player2ID: i64p(3), WinnerID: i64p(3)},
			{ID: "4", Round: -1, Identifier: "D", State: "complete", Scores: "2 - 0",
				Player1ID: i64p(2), Player2ID: i64p(4), WinnerID: i64p(2)},
		},
	}
	svc := newSvc(t, st, f)

	_, view, err := svc.ListEventMatches(context.Background(), evID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if view.BracketURL != "https://challonge.com/twostage" {
		t.Fatalf("bracket url = %q", view.BracketURL)
	}
	if f.participantN != 1 || f.matchesN != 1 {
		t.Fatalf("participant/list calls = %d/%d, want 1/1", f.participantN, f.matchesN)
	}
	// Two groups of two -> 1 RR match each = 2 group matches; rest is the top cut.
	if view.GroupTotal != 2 || view.BracketTotal != 2 || len(view.Matches) != 4 {
		t.Fatalf("view totals = group %d bracket %d / %d matches", view.GroupTotal, view.BracketTotal, len(view.Matches))
	}
	for i, want := range []string{"group", "group", "bracket", "bracket"} {
		if view.Matches[i].Stage != want {
			t.Fatalf("matches[%d].stage = %q, want %q", i, view.Matches[i].Stage, want)
		}
	}
	if view.Matches[0].Player1 == nil || view.Matches[0].Player1.Name != "alice" ||
		view.Matches[0].Player2.Name != "bob" || view.Matches[0].Winner != "player1" {
		t.Fatalf("group match = %+v", view.Matches[0])
	}
	if view.Matches[2].Player1.Name != "alice" || view.Matches[2].Player2.Name != "carol" ||
		view.Matches[2].Winner != "player2" {
		t.Fatalf("bracket match = %+v", view.Matches[2])
	}
}

// AC-R6.6: an event with no bracket yet -> empty view, no Challonge traffic.
func TestAC_R6_6_ListEventMatchesNoBracketIsEmpty(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, false)
	reg, err := st.GetRegistrationByID(context.Background(), regID)
	if err != nil {
		t.Fatalf("get reg: %v", err)
	}
	f := &fakeAPI{}
	svc := newSvc(t, st, f)

	_, view, err := svc.ListEventMatches(context.Background(), reg.EventID)
	if err != nil {
		t.Fatalf("list matches without bracket: %v", err)
	}
	if view.BracketURL != "" || view.GroupTotal != 0 || view.BracketTotal != 0 || len(view.Matches) != 0 {
		t.Fatalf("expected empty view, got %+v", view)
	}
	if f.participantN != 0 || f.matchesN != 0 {
		t.Fatal("no Challonge traffic expected without a bracket")
	}
}

// AC-R6.6: Challonge down -> clear domain.ErrChallonge (502 upstream).
func TestAC_R6_6_ListEventMatchesChallongeDown(t *testing.T) {
	st := store.NewMemoryStore()
	evID := seedBracketEvent(t, st, "99")
	f := &fakeAPI{participantErr: errors.New("Challonge 503: down")}
	svc := newSvc(t, st, f)

	if _, _, err := svc.ListEventMatches(context.Background(), evID); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want domain.ErrChallonge", err)
	}
}
