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
