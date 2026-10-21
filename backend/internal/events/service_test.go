package events

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

func newTestSvc(t *testing.T) (*Service, *store.MemoryStore) {
	t.Helper()
	st := store.NewMemoryStore()
	svc := NewService(st)
	return svc, st
}

// AC-R2.1 (service): an admin-created event appears on the public list once it
// is open; draft and completed events stay hidden from participants.
func TestAC_R2_1_Service_PublicListShowsOpenEvent(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestSvc(t)
	now := time.Now().UTC()

	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}

	openEvent, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Blaze Cup", Date: now.Add(24 * time.Hour),
		PriceIDR: 50000, Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create open event: %v", err)
	}
	// Draft event must not be listed publicly.
	if _, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Secret Draft", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusDraft,
	}); err != nil {
		t.Fatalf("create draft event: %v", err)
	}
	// Completed event must not be listed publicly either.
	if _, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Old Completed", Date: now.Add(-24 * time.Hour),
		Status: domain.EventStatusCompleted,
	}); err != nil {
		t.Fatalf("create completed event: %v", err)
	}

	// No season id -> every season is listed.
	pub, err := svc.ListPublicEvents(ctx, "")
	if err != nil {
		t.Fatalf("list public: %v", err)
	}
	if len(pub) != 1 || pub[0].ID != openEvent.ID {
		got := []string{}
		for _, e := range pub {
			got = append(got, e.Name)
		}
		t.Fatalf("public events = %v, want only the open event", got)
	}
	// Sanity: memory store also lets admins see every event.
	all, err := st.ListEvents(ctx)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 events stored, got %d", len(all))
	}
}

// D81 — the participant list is every open/closed event across all seasons,
// not just the admin's default season. A completed event is history in every
// season, and the optional season filter still narrows the list on request.
func TestD81_PublicListSpansSeasonsAndHidesCompleted(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestSvc(t)
	now := time.Now().UTC()

	first, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2025-1", StartsAt: now.Add(-200 * 24 * time.Hour), EndsAt: now.Add(-100 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create first season: %v", err)
	}
	second, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create second season: %v", err)
	}

	oldOpen, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: first.ID, Name: "Last season open", Date: now.Add(-150 * 24 * time.Hour),
		Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create old open event: %v", err)
	}
	oldDone, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: first.ID, Name: "Last season completed", Date: now.Add(-160 * 24 * time.Hour),
		Status: domain.EventStatusCompleted,
	})
	if err != nil {
		t.Fatalf("create old completed event: %v", err)
	}
	newClosed, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: second.ID, Name: "This season closed", Date: now,
		Status: domain.EventStatusClosed,
	})
	if err != nil {
		t.Fatalf("create new closed event: %v", err)
	}
	newDone, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: second.ID, Name: "This season completed", Date: now.Add(-24 * time.Hour),
		Status: domain.EventStatusCompleted,
	})
	if err != nil {
		t.Fatalf("create new completed event: %v", err)
	}

	pub, err := svc.ListPublicEvents(ctx, "")
	if err != nil {
		t.Fatalf("list public: %v", err)
	}
	if len(pub) != 2 {
		t.Fatalf("public events = %d, want 2 across seasons: %+v", len(pub), pub)
	}
	// Open registration comes first even though its date is older; closed
	// events follow newest-first.
	if pub[0].ID != oldOpen.ID || pub[1].ID != newClosed.ID {
		t.Fatalf("public order = [%s, %s], want [%s, %s]",
			pub[0].Name, pub[1].Name, oldOpen.Name, newClosed.Name)
	}
	seen := map[string]bool{}
	for _, e := range pub {
		seen[e.ID] = true
		if e.ID == oldDone.ID || e.ID == newDone.ID {
			t.Fatalf("completed event %q was listed", e.Name)
		}
	}
	if !seen[oldOpen.ID] || !seen[newClosed.ID] {
		t.Fatalf("expected both open/closed events, got %+v", pub)
	}

	// The optional filter still narrows the list to the season asked for.
	onlyFirst, err := svc.ListPublicEvents(ctx, first.ID)
	if err != nil {
		t.Fatalf("list first season: %v", err)
	}
	if len(onlyFirst) != 1 || onlyFirst[0].ID != oldOpen.ID {
		t.Fatalf("first-season events = %+v, want only %q", onlyFirst, oldOpen.Name)
	}
}

// D17 (deck format): an event created without a deck size defaults to 1G; a
// 3G event stores deck_size 3 and every read returns it.
func TestDeckSize_DefaultIs1G_And3GStored(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestSvc(t)
	now := time.Now().UTC()
	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}

	oneG, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "1G Cup", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create 1G event: %v", err)
	}
	if oneG.DeckSize != 1 {
		t.Fatalf("default deck size = %d, want 1", oneG.DeckSize)
	}

	threeG, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "3G Cup", Date: now.Add(24 * time.Hour),
		DeckSize: 3, Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create 3G event: %v", err)
	}
	if threeG.DeckSize != 3 {
		t.Fatalf("deck size = %d, want 3", threeG.DeckSize)
	}

	// Read back through the store (what the API lists).
	got, err := st.GetEvent(ctx, threeG.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeckSize != 3 {
		t.Fatalf("stored deck size = %d, want 3", got.DeckSize)
	}
}

// D17: a negative deck size is rejected; updating without deck_size keeps the
// existing format.
// R2.8 — an admin edits the event's name, date, price, Challonge link and the
// season (leaderboard) it counts toward. A nil link keeps the current one; an
// empty string clears it so the admin can go back to "no bracket yet".
func TestR2_8_UpdateEvent_AllEditableFields(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestSvc(t)
	now := time.Now().UTC()
	first, _ := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	second, _ := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-2", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	link := "https://challonge.com/blaze"
	ev, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: first.ID, Name: "Blaze Cup", Date: now.Add(24 * time.Hour),
		PriceIDR: 50000, Status: domain.EventStatusDraft, ChallongeURL: &link,
	})
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	// Pretend the link has already been resolved against Challonge. An edit
	// that leaves the link alone must keep that id.
	stored, err := st.GetEvent(ctx, ev.ID)
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	stored.ChallongeTournamentID = "77"
	if err := st.UpdateEvent(ctx, stored); err != nil {
		t.Fatalf("store resolved id: %v", err)
	}
	renamedOnly, err := svc.UpdateEvent(ctx, ev.ID, EventInput{Name: "Blaze Cup Renamed"})
	if err != nil {
		t.Fatalf("rename only: %v", err)
	}
	if renamedOnly.ChallongeTournamentID != "77" {
		t.Fatalf("resolved id after rename = %q, want 77 kept", renamedOnly.ChallongeTournamentID)
	}

	newDate := now.Add(72 * time.Hour)
	newLink := "https://challonge.com/blaze-edited"
	edited, err := svc.UpdateEvent(ctx, ev.ID, EventInput{
		SeasonID: second.ID, Name: "Blaze Cup Edited", Date: newDate,
		PriceIDR: 75000, ChallongeURL: &newLink,
	})
	if err != nil {
		t.Fatalf("update event: %v", err)
	}
	if edited.Name != "Blaze Cup Edited" || !edited.Date.Equal(newDate) ||
		edited.PriceIDR != 75000 || edited.SeasonID != second.ID ||
		edited.SeasonName != second.Name || edited.ChallongeURL == nil ||
		*edited.ChallongeURL != newLink {
		t.Fatalf("edited event = %+v", edited)
	}
	// Moving the bracket link must clear the resolved Challonge id: the new URL
	// is resolved on the next add/sync, never pointed at the old tournament.
	if edited.ChallongeTournamentID != "" {
		t.Fatalf("challonge id = %q, want cleared", edited.ChallongeTournamentID)
	}

	// Nil keeps the link; empty clears it (create/edit flow R6.2).
	kept, err := svc.UpdateEvent(ctx, ev.ID, EventInput{Name: "Kept"})
	if err != nil {
		t.Fatalf("update keeping link: %v", err)
	}
	if kept.ChallongeURL == nil || *kept.ChallongeURL != newLink {
		t.Fatalf("link after nil update = %v, want %s", kept.ChallongeURL, newLink)
	}
	cleared, err := svc.UpdateEvent(ctx, ev.ID, EventInput{ChallongeURL: strPtr("")})
	if err != nil {
		t.Fatalf("clear link: %v", err)
	}
	if cleared.ChallongeURL != nil {
		t.Fatalf("link after clear = %v, want nil", *cleared.ChallongeURL)
	}

	// An unknown target season is a normal not-found, not a silent keep.
	if _, err := svc.UpdateEvent(ctx, ev.ID, EventInput{SeasonID: "missing"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing season error = %v, want ErrNotFound", err)
	}
}

// R2.8 — once the bracket's results are synced, the event's season is fixed:
// the match rows already carry the season they were folded into.
func TestR2_8_UpdateEvent_SeasonLockedAfterResults(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestSvc(t)
	now := time.Now().UTC()
	first, _ := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	second, _ := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-2", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	ev, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: first.ID, Name: "Blaze Cup", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if err := st.RecordMatch(ctx, domain.MatchResult{
		SeasonID: first.ID, EventID: ev.ID, Source: "challonge", ExternalID: "m1",
		A: domain.MatchSide{Name: "a"}, B: domain.MatchSide{Name: "b"}, ScoreA: 1,
	}); err != nil {
		t.Fatalf("record match: %v", err)
	}

	if _, err := svc.UpdateEvent(ctx, ev.ID, EventInput{SeasonID: second.ID}); !errors.Is(err, domain.ErrEventHasResults) {
		t.Fatalf("season move after results = %v, want ErrEventHasResults", err)
	}
	// Other edits still work on a synced event.
	renamed, err := svc.UpdateEvent(ctx, ev.ID, EventInput{Name: "Still editable"})
	if err != nil {
		t.Fatalf("rename synced event: %v", err)
	}
	if renamed.SeasonID != first.ID {
		t.Fatalf("season = %s, want unchanged %s", renamed.SeasonID, first.ID)
	}
}

func strPtr(s string) *string { return &s }

func TestDeckSize_InvalidRejected_UpdateKeepsFormat(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestSvc(t)
	now := time.Now().UTC()
	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}

	threeG, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "3G Cup", Date: now.Add(24 * time.Hour),
		DeckSize: 3, Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create 3G event: %v", err)
	}

	// Rename via update without touching deck_size → format stays 3G.
	renamed, err := svc.UpdateEvent(ctx, threeG.ID, EventInput{Name: "3G Cup v2"})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if renamed.DeckSize != 3 {
		t.Fatalf("deck size after update = %d, want 3 kept", renamed.DeckSize)
	}

	// Explicitly bump to 5G.
	bigger, err := svc.UpdateEvent(ctx, threeG.ID, EventInput{DeckSize: 5})
	if err != nil {
		t.Fatalf("update deck: %v", err)
	}
	if bigger.DeckSize != 5 {
		t.Fatalf("deck size = %d, want 5", bigger.DeckSize)
	}

	// A missing/negative deck on create is normalized to 1G (never invalid).
	bad, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Bad", Date: now.Add(24 * time.Hour), DeckSize: -1,
	})
	if err != nil {
		t.Fatalf("create with negative deck: %v", err)
	}
	if bad.DeckSize != 1 {
		t.Fatalf("deck after -1 = %d, want normalized to 1", bad.DeckSize)
	}
}

// D36: an event created without an explicit flag is rated — the web app only
// ever runs ranked events (an unrated one is played in plain Challonge, where
// we never see its matches), but the field itself stays settable.
func TestCreateEventDefaultsToRated(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestSvc(t)
	now := time.Now().UTC()
	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}

	def, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Blaze Cup", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if !def.IsRated {
		t.Error("an event created without is_rated must be rated (D36)")
	}

	off := false
	explicit, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Side Bracket", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen, IsRated: &off,
	})
	if err != nil {
		t.Fatalf("create explicit event: %v", err)
	}
	if explicit.IsRated {
		t.Error("an explicit is_rated=false must still be honoured")
	}
}

// AC-R2.4 (service): every event carries a join code from creation, two events
// never share one, and the code resolves forgiving case and surrounding spaces
// the way the proof code does — it is read off a shared image and retyped.
func TestAC_R2_4_JoinCode(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestSvc(t)
	now := time.Now().UTC()
	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}

	ev, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Blaze Cup", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if len(ev.JoinCode) != 8 {
		t.Fatalf("join code = %q, want 8 characters", ev.JoinCode)
	}
	for _, c := range ev.JoinCode {
		if !strings.ContainsRune("ABCDEFGHJKMNPQRSTUVWXYZ23456789", c) {
			t.Fatalf("join code %q has a character that is not in the alphabet (no I/L/O/0/1)", ev.JoinCode)
		}
	}

	other, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Side Bracket", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen,
	})
	if err != nil {
		t.Fatalf("create second event: %v", err)
	}
	if other.JoinCode == ev.JoinCode {
		t.Fatal("two events must never share a join code")
	}

	// Resolution forgives case and spaces, and an edit never re-rolls the code:
	// a link already shared in a group chat has to keep working.
	got, err := svc.ResolveJoinCode(ctx, "  "+strings.ToLower(ev.JoinCode)+" ")
	if err != nil {
		t.Fatalf("resolve join code: %v", err)
	}
	if got.ID != ev.ID {
		t.Fatalf("resolved %s, want %s", got.ID, ev.ID)
	}
	updated, err := svc.UpdateEvent(ctx, ev.ID, EventInput{Location: "Bandung"})
	if err != nil {
		t.Fatalf("update event: %v", err)
	}
	if updated.JoinCode != ev.JoinCode {
		t.Fatalf("join code changed to %q on an edit", updated.JoinCode)
	}

	if _, err := svc.ResolveJoinCode(ctx, "NOSUCHCD"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown code: got %v, want ErrNotFound", err)
	}
	if _, err := svc.ResolveJoinCode(ctx, "   "); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("blank code: got %v, want ErrNotFound", err)
	}

	// The store is what enforces uniqueness: a hand-set colliding code is
	// refused, which is what makes the service's mint-and-retry loop safe.
	clash := other
	clash.Name = "Copycat"
	clash.JoinCode = ev.JoinCode
	if err := st.UpdateEvent(ctx, clash); !errors.Is(err, domain.ErrJoinCodeTaken) {
		t.Fatalf("duplicate join code: got %v, want ErrJoinCodeTaken", err)
	}
}

// R2.4: an event that predates the join code gets one at boot, and the backfill
// leaves a code that already exists exactly as it is.
func TestBackfillJoinCodes(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestSvc(t)
	now := time.Now().UTC()
	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}
	legacy := domain.Event{
		ID: "legacy", SeasonID: sn.ID, Name: "Old Cup", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen, DeckSize: 1, CreatedAt: now,
	}
	if _, err := st.CreateEvent(ctx, legacy); err != nil {
		t.Fatalf("seed legacy event: %v", err)
	}

	if err := svc.BackfillJoinCodes(ctx); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	fixed, err := st.GetEvent(ctx, "legacy")
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if len(fixed.JoinCode) != 8 {
		t.Fatalf("backfilled join code = %q, want 8 characters", fixed.JoinCode)
	}

	// Idempotent: a second run leaves the code alone.
	if err := svc.BackfillJoinCodes(ctx); err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	again, _ := st.GetEvent(ctx, "legacy")
	if again.JoinCode != fixed.JoinCode {
		t.Fatalf("second backfill re-rolled the code: %q -> %q", fixed.JoinCode, again.JoinCode)
	}
}

// Security — a Challonge link is rendered as an anchor on public event cards,
// so only an absolute http(s) URL may be stored. A javascript: value would be
// stored XSS on every browser that clicks it.
func TestChallongeURLMustBeHTTP(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestSvc(t)
	now := time.Now().UTC()
	sn, err := svc.CreateSeason(ctx, SeasonInput{
		Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create season: %v", err)
	}

	for _, bad := range []string{"javascript:alert(1)", "data:text/html,<script>", "not a url", "//evil.example/bracket"} {
		url := bad
		_, err := svc.CreateEvent(ctx, EventInput{
			SeasonID: sn.ID, Name: "Cup", Date: now.Add(24 * time.Hour), ChallongeURL: &url,
		})
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("%q accepted: err = %v", bad, err)
		}
	}

	good := "https://challonge.com/beytenzorg"
	ev, err := svc.CreateEvent(ctx, EventInput{
		SeasonID: sn.ID, Name: "Cup", Date: now.Add(24 * time.Hour), ChallongeURL: &good,
	})
	if err != nil {
		t.Fatalf("valid URL rejected: %v", err)
	}
	if ev.ChallongeURL == nil || *ev.ChallongeURL != good {
		t.Fatalf("stored URL = %v, want %q", ev.ChallongeURL, good)
	}
}
