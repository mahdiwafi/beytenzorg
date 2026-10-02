package events

import (
	"context"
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

	// No season id -> current season is picked automatically.
	pub, _, err := svc.ListPublicEvents(ctx, "")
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
