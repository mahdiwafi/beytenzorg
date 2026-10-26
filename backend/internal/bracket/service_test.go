package bracket

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// fakeAPI is an in-memory Challonge double for the R6 service tests. It covers
// only what the app actually does (D56): resolving the admin's linked bracket
// and adding players to it — the app never creates a tournament.
type fakeAPI struct {
	resolveTour Tournament
	resolveErr  error
	resolveSlug string
	resolveN    int

	addID       int64
	addErr      error
	addErrNames map[string]error // per-name failures, e.g. a duplicate-name rejection
	addIn       []AddParticipantInput

	updateID   int64
	updateName string
	updateErr  error
	updateN    int

	participants   []Participant
	participantN   int
	participantErr error

	matches    []Match
	matchesErr error
	matchesN   int
}

func (f *fakeAPI) ResolveTournament(_ context.Context, slug string) (Tournament, error) {
	f.resolveSlug = slug
	f.resolveN++
	return f.resolveTour, f.resolveErr
}

func (f *fakeAPI) AddParticipant(_ context.Context, _ string, in AddParticipantInput) (int64, error) {
	f.addIn = append(f.addIn, in)
	if err, ok := f.addErrNames[in.Name]; ok {
		return 0, err
	}
	return f.addID, f.addErr
}

func (f *fakeAPI) UpdateParticipant(_ context.Context, _ string, participantID int64, name string) error {
	f.updateN++
	f.updateID = participantID
	f.updateName = name
	return f.updateErr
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
// event (optionally with the Challonge bracket link the admin set) into the
// store.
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

// AC-R6.1: a confirmed registration on an event with a linked bracket is added
// by app username; the Challonge participant id is stored and the status
// becomes added_to_bracket.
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
	if len(f.addIn) != 1 || f.addIn[0].Name != user.Username {
		t.Fatalf("participant input = %+v, want the app username of %s", f.addIn, user.Username)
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

// D104: when Challonge says the player's name is already on the bracket (a
// previous add reached Challonge but the app lost the id, or the entry was made
// by hand), the app adopts that participant instead of failing forever.
func TestD104_AddToBracketAdoptsExistingParticipant(t *testing.T) {
	st := store.NewMemoryStore()
	regID, user := seedFixture(t, st, true)
	f := &fakeAPI{
		resolveTour:  Tournament{ID: "77", URL: "https://challonge.com/blaze-cup-s1"},
		addErr:       ErrParticipantExists,
		participants: []Participant{{ID: 900, Name: user.Username}},
	}
	svc := newSvc(t, st, f)

	reg, err := svc.AddToBracket(context.Background(), regID)
	if err != nil {
		t.Fatalf("add to bracket: %v", err)
	}
	if reg.Status != domain.RegStatusAddedToBracket || reg.ChallongeParticipantID != "900" {
		t.Fatalf("registration = %+v, want it linked to participant 900", reg)
	}
	if len(f.addIn) != 1 || f.participantN != 1 {
		t.Fatalf("calls: add=%v list=%d, want one add then one participant list", f.addIn, f.participantN)
	}
}

// A duplicate rejection with no matching participant is still a failure: the
// registration stays confirmed (retryable) rather than being linked to the
// wrong player.
func TestD104_DuplicateWithoutMatchStaysConfirmed(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	f := &fakeAPI{
		resolveTour:  Tournament{ID: "77", URL: "https://challonge.com/blaze-cup-s1"},
		addErr:       ErrParticipantExists,
		participants: []Participant{{ID: 901, Name: "someone_else"}},
	}
	svc := newSvc(t, st, f)

	_, err := svc.AddToBracket(context.Background(), regID)
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want ErrChallonge", err)
	}
	reg, _ := st.GetRegistrationByID(context.Background(), regID)
	if reg.Status != domain.RegStatusConfirmed || reg.ChallongeParticipantID != "" {
		t.Fatalf("registration changed: %+v", reg)
	}
}

// AC-R6.2: an event with no bracket linked is ErrNoBracket and nothing is
// created — the app never builds a tournament (D56).
func TestAC_R6_2_NoLinkIsErrNoBracket(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, false)
	f := &fakeAPI{}
	svc := newSvc(t, st, f)

	_, err := svc.AddToBracket(context.Background(), regID)
	if !errors.Is(err, domain.ErrNoBracket) {
		t.Fatalf("error = %v, want ErrNoBracket", err)
	}
	if len(f.addIn) != 0 || f.resolveN != 0 {
		t.Fatalf("no Challonge traffic expected without a link: add=%v resolve=%d", f.addIn, f.resolveN)
	}
	reg, gerr := st.GetRegistrationByID(context.Background(), regID)
	if gerr != nil {
		t.Fatalf("get registration: %v", gerr)
	}
	if reg.Status != domain.RegStatusConfirmed {
		t.Fatalf("status = %s, want confirmed (nothing happened)", reg.Status)
	}
}

// AC-R6.3: when Challonge errors, the API error is clear and the registration
// stays confirmed so the admin can retry successfully afterwards.
func TestAC_R6_3_ChallongeDownStaysConfirmedThenRetrySucceeds(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	f := &fakeAPI{resolveErr: errors.New("Challonge 503: rate limited")}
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
	f.resolveErr = nil
	f.resolveTour = Tournament{ID: "123", URL: "https://challonge.com/blaze-cup-s1"}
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
// tournament id, and/or carrying the admin's bracket link) with three
// registrations: two confirmed, one still registered (never confirmed).
func seedSyncEvent(t *testing.T, st store.Store, bracketID, link string) (eventID string, confirmed []domain.Registration, pending domain.Registration) {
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
	if link != "" {
		u := link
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

// Event-card sync: the event's linked bracket is resolved and only the two
// confirmed registrations are added (the registered-only one is skipped).
func TestSyncConfirmedToBracket_ResolvesLinkAddsOnlyConfirmed(t *testing.T) {
	const link = "https://challonge.com/abc"
	st := store.NewMemoryStore()
	evID, confirmed, pending := seedSyncEvent(t, st, "", link)
	f := &fakeAPI{resolveTour: Tournament{ID: "99", URL: link}, addID: 701}
	svc := newSvc(t, st, f)

	stats, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Added != 2 || stats.NotConfirmed != 1 ||
		stats.AlreadyAdded != 0 || len(stats.Failures) != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.BracketURL != link {
		t.Fatalf("bracket url = %q", stats.BracketURL)
	}
	if f.resolveN != 1 || f.resolveSlug != "abc" {
		t.Fatalf("resolve = %d/%q, want 1/abc", f.resolveN, f.resolveSlug)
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

// D104: the event-wide sync adopts an existing participant by name, so a
// duplicate left by an earlier partial sync clears instead of failing every
// run. Matching forgives case and surrounding spaces, like the proof code.
func TestD104_SyncAdoptsExistingParticipantByName(t *testing.T) {
	const link = "https://challonge.com/abc"
	st := store.NewMemoryStore()
	evID, confirmed, _ := seedSyncEvent(t, st, "", link)
	f := &fakeAPI{
		resolveTour:  Tournament{ID: "99", URL: link},
		addID:        701,
		addErrNames:  map[string]error{"sync_one": ErrParticipantExists},
		participants: []Participant{{ID: 900, Name: "  SYNC_ONE "}},
	}
	svc := newSvc(t, st, f)

	stats, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Added != 2 || len(stats.Failures) != 0 {
		t.Fatalf("stats = %+v, want both players added without a failure", stats)
	}
	byName := map[string]domain.Registration{}
	for _, reg := range confirmed {
		got, _ := st.GetRegistrationByID(context.Background(), reg.ID)
		byName[got.ChallongeParticipantID] = got
	}
	adopted, ok := byName["900"]
	if !ok || adopted.Status != domain.RegStatusAddedToBracket {
		t.Fatalf("existing participant was not adopted: %+v", byName)
	}
	if _, ok := byName["701"]; !ok {
		t.Fatalf("the other player was not added normally: %+v", byName)
	}
}

// Idempotency: an event already linked to a bracket uses it (no resolve), and a
// registration already added_to_bracket is skipped.
func TestSyncConfirmedToBracket_IdempotentSkipsAlreadyAdded(t *testing.T) {
	const link = "https://challonge.com/existing"
	st := store.NewMemoryStore()
	evID, confirmed, _ := seedSyncEvent(t, st, "55", link)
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
	if stats.Added != 1 || stats.AlreadyAdded != 1 || stats.NotConfirmed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.BracketURL != link {
		t.Fatalf("bracket url = %q", stats.BracketURL)
	}
	if f.resolveN != 0 {
		t.Fatalf("must not re-resolve when the tournament id is already stored: %d", f.resolveN)
	}
	if len(f.addIn) != 1 || f.addIn[0].Name != "sync_two" {
		t.Fatalf("added participants = %+v", f.addIn)
	}
}

// An event with no bracket link is ErrNoBracket — the sync creates nothing
// (R6.2/D56) and no registration is touched.
func TestSyncConfirmedToBracket_NoLinkIsErrNoBracket(t *testing.T) {
	st := store.NewMemoryStore()
	evID, confirmed, _ := seedSyncEvent(t, st, "", "")
	f := &fakeAPI{}
	svc := newSvc(t, st, f)

	if _, err := svc.SyncConfirmedToBracket(context.Background(), evID); !errors.Is(err, domain.ErrNoBracket) {
		t.Fatalf("error = %v, want ErrNoBracket", err)
	}
	if len(f.addIn) != 0 {
		t.Fatalf("no Challonge traffic expected without a link: %+v", f.addIn)
	}
	reg, _ := st.GetRegistrationByID(context.Background(), confirmed[0].ID)
	if reg.Status != domain.RegStatusConfirmed {
		t.Fatalf("confirmed reg changed: %+v", reg)
	}
}

// AC-R6.3 for the event action: when Challonge is down the sync errors clearly
// and confirmed registrations stay confirmed (retryable); a retry succeeds.
func TestSyncConfirmedToBracket_ChallongeDownReturnsErrAndRetrySucceeds(t *testing.T) {
	const link = "https://challonge.com/abc"
	st := store.NewMemoryStore()
	evID, confirmed, _ := seedSyncEvent(t, st, "", link)
	f := &fakeAPI{resolveErr: errors.New("Challonge 503: down")}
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

	f.resolveErr = nil
	f.resolveTour = Tournament{ID: "99", URL: link}
	f.addID = 702
	stats, err := svc.SyncConfirmedToBracket(context.Background(), evID)
	if err != nil {
		t.Fatalf("retry sync: %v", err)
	}
	if stats.Added != 2 {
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
		resolveTour: Tournament{
			ID: "99", URL: "https://challonge.com/twostage",
			GroupStage: &GroupStage{StageType: "round robin", RRIterations: 1},
		},
		participants: []Participant{
			{ID: 1, Name: "alice", GroupID: &g1}, {ID: 2, Name: "bob", GroupID: &g1},
			{ID: 3, Name: "carol", GroupID: &g2}, {ID: 4, Name: "dave", GroupID: &g2},
		},
		matches: []Match{
			{ID: "1", Round: 1, Identifier: "A", State: "complete", Scores: "4 - 1",
				Player1ID: i64p(1), Player2ID: i64p(2), WinnerID: i64p(1)},
			{ID: "2", Round: 1, Identifier: "B", State: "complete", Scores: "3 - 2",
				Player1ID: i64p(3), Player2ID: i64p(4), WinnerID: i64p(3)},
			{ID: "3", Round: 1, Identifier: "A", State: "complete", Scores: "3 - 5",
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

// D106: a Swiss group stage is not a round robin. With four players and two
// Swiss rounds the group half is 4 matches, not the 6 a round-robin count would
// expect; the last two matches are the top cut and must be labelled that way.
func TestD106_ListEventMatchesSwissGroups(t *testing.T) {
	st := store.NewMemoryStore()
	evID := seedBracketEvent(t, st, "99")
	g := int64(7)
	f := &fakeAPI{
		resolveTour: Tournament{
			ID: "99", URL: "https://challonge.com/twostage",
			GroupStage: &GroupStage{StageType: "swiss", SwissRounds: 2},
		},
		participants: []Participant{
			{ID: 1, Name: "alice", GroupID: &g}, {ID: 2, Name: "bob", GroupID: &g},
			{ID: 3, Name: "carol", GroupID: &g}, {ID: 4, Name: "dave", GroupID: &g},
		},
		matches: []Match{
			{ID: "1", Round: 1, Identifier: "A", State: "complete", Scores: "4 - 1", Player1ID: i64p(1), Player2ID: i64p(2), WinnerID: i64p(1)},
			{ID: "2", Round: 1, Identifier: "B", State: "complete", Scores: "4 - 2", Player1ID: i64p(3), Player2ID: i64p(4), WinnerID: i64p(3)},
			{ID: "3", Round: 2, Identifier: "C", State: "complete", Scores: "1 - 4", Player1ID: i64p(1), Player2ID: i64p(3), WinnerID: i64p(3)},
			{ID: "4", Round: 2, Identifier: "D", State: "complete", Scores: "4 - 3", Player1ID: i64p(2), Player2ID: i64p(4), WinnerID: i64p(2)},
			{ID: "5", Round: 1, Identifier: "A", State: "complete", Scores: "4 - 0", Player1ID: i64p(1), Player2ID: i64p(4), WinnerID: i64p(1)},
			{ID: "6", Round: 0, Identifier: "B", State: "complete", Scores: "2 - 4", Player1ID: i64p(3), Player2ID: i64p(1), WinnerID: i64p(1)},
		},
	}
	svc := newSvc(t, st, f)

	_, view, err := svc.ListEventMatches(context.Background(), evID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if view.GroupTotal != 4 || view.BracketTotal != 2 || len(view.Matches) != 6 {
		t.Fatalf("view totals = group %d bracket %d / %d matches", view.GroupTotal, view.BracketTotal, len(view.Matches))
	}
	for i, want := range []string{"group", "group", "group", "group", "bracket", "bracket"} {
		if view.Matches[i].Stage != want {
			t.Fatalf("matches[%d].stage = %q, want %q", i, view.Matches[i].Stage, want)
		}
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

// R8.7/D70 — the bracket's score string is where the rating margin comes from.
func TestScoreRounds(t *testing.T) {
	cases := []struct {
		scores string
		a, b   int
		ok     bool
	}{
		{"4 - 3", 4, 3, true},
		{"4 - 0", 4, 0, true},
		{"3 - 4", 3, 4, true}, // the player-2 win: the string keeps bracket order
		{"5 - 1", 5, 1, true},
		{"6 - 2", 6, 2, true},
		{"0 - 0", 0, 0, true},
		{"4–3", 4, 3, true}, // an en dash is tolerated
		{"4 - 3, 2 - 1", 0, 0, false},
		{"", 0, 0, false},
	}
	for _, c := range cases {
		a, b, ok := ScoreRounds(c.scores)
		if a != c.a || b != c.b || ok != c.ok {
			t.Errorf("ScoreRounds(%q) = (%d, %d, %v), want (%d, %d, %v)", c.scores, a, b, ok, c.a, c.b, c.ok)
		}
	}
}

// D82 — a linked bracket with no participants has no matches to list. The
// viewer must get an empty result, not a Challonge error, and the matches
// endpoint must not be called at all.
func TestD82_EmptyBracketListsNoMatches(t *testing.T) {
	st := store.NewMemoryStore()
	fake := &fakeAPI{
		participants: nil,
		matchesErr:   errors.New("challonge: no matches for an empty tournament"),
	}
	svc := NewService(st, WithAPI(fake), WithLogf(func(string, ...any) {}))
	_, _ = seedFixture(t, st, true)

	// seedFixture does not return the event id; there is exactly one event in
	// the fixture, and the store exposes the list.
	ctx := context.Background()
	all, err := st.ListEvents(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("list events: %v (%d)", err, len(all))
	}
	ev, view, err := svc.ListEventMatches(ctx, all[0].ID)
	if err != nil {
		t.Fatalf("empty bracket must not error: %v", err)
	}
	if ev.ID != all[0].ID {
		t.Fatalf("event = %q, want %q", ev.ID, all[0].ID)
	}
	if len(view.Matches) != 0 {
		t.Fatalf("matches = %d, want 0", len(view.Matches))
	}
	// The handler serialises this view directly. A nil slice becomes JSON null,
	// which clients that read `.length` crash on — an empty bracket must send
	// [] instead (D82).
	body, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	var wire struct {
		Matches []MatchRow `json:"matches"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatalf("unmarshal view: %v", err)
	}
	if wire.Matches == nil {
		t.Fatalf("matches serialised as null: %s", body)
	}
	if fake.matchesN != 0 {
		t.Fatalf("ListMatches called %d times for an empty bracket", fake.matchesN)
	}
	if fake.participantN != 1 {
		t.Fatalf("ListParticipants called %d times, want 1", fake.participantN)
	}
}

// D55 + the OTW marker: a player marked Arriving Late enters the bracket with
// " (OTW)" after the app username; the participant id and account are the same,
// so the RP link is unaffected.
func TestAddToBracket_ArrivingLateUsesOTWSuffix(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	ctx := context.Background()

	reg, err := st.GetRegistrationByID(ctx, regID)
	if err != nil {
		t.Fatalf("get registration: %v", err)
	}
	reg.CheckinMark = domain.MarkArrivingLate
	if err := st.UpdateRegistration(ctx, reg); err != nil {
		t.Fatalf("mark late: %v", err)
	}

	f := &fakeAPI{
		resolveTour: Tournament{ID: "77", URL: "https://challonge.com/blaze-cup-s1"},
		addID:       501,
	}
	svc := newSvc(t, st, f)
	if _, err := svc.AddToBracket(ctx, regID); err != nil {
		t.Fatalf("add to bracket: %v", err)
	}
	if len(f.addIn) != 1 || f.addIn[0].Name != "blader_one (OTW)" {
		t.Fatalf("bracket names = %+v, want one \"blader_one (OTW)\"", f.addIn)
	}
}

// The marker comes off when the desk marks the player Verified: the same
// Challonge participant is renamed, never re-created.
func TestRenameInBracket_ClearsOTWSuffix(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	ctx := context.Background()

	reg, err := st.GetRegistrationByID(ctx, regID)
	if err != nil {
		t.Fatalf("get registration: %v", err)
	}
	reg.Status = domain.RegStatusAddedToBracket
	reg.CheckinMark = domain.MarkArrivingLate
	reg.ChallongeParticipantID = "777"
	if err := st.UpdateRegistration(ctx, reg); err != nil {
		t.Fatalf("store participant: %v", err)
	}

	f := &fakeAPI{
		resolveTour: Tournament{ID: "77", URL: "https://challonge.com/blaze-cup-s1"},
	}
	svc := newSvc(t, st, f)
	if err := svc.RenameInBracket(ctx, regID); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if f.updateN != 1 || f.updateID != 777 || f.updateName != "blader_one" {
		t.Fatalf("update = (%d, %d, %q), want one rename of 777 to blader_one",
			f.updateN, f.updateID, f.updateName)
	}
	if f.addID != 0 {
		t.Fatal("rename must not add a second participant")
	}
}

// A player who never reached a bracket has nothing to rename.
func TestRenameInBracket_NoParticipantIsNoOp(t *testing.T) {
	st := store.NewMemoryStore()
	regID, _ := seedFixture(t, st, true)
	f := &fakeAPI{}
	svc := newSvc(t, st, f)
	if err := svc.RenameInBracket(context.Background(), regID); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if f.updateN != 0 {
		t.Fatalf("renamed %d times, want 0", f.updateN)
	}
}
