package checkin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// seedCheckinDeck is seedCheckin for a chosen event format (deck = G count).
func seedCheckinDeck(t *testing.T, deck int) (store.Store, domain.Event, domain.Registration) {
	t.Helper()
	ctx := context.Background()
	st := store.NewMemoryStore()
	seedParts(t, st)
	now := time.Now().UTC()
	sn, err := st.CreateSeason(ctx, domain.Season{
		ID: "season-1", Name: "2026-1", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("season: %v", err)
	}
	ev, err := st.CreateEvent(ctx, domain.Event{
		ID: "event-1", SeasonID: sn.ID, Name: "3G Cup", Date: now.Add(48 * time.Hour),
		Status: domain.EventStatusOpen, PriceIDR: 50000, DeckSize: deck,
	})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	if err := st.CreateUser(ctx, domain.User{
		ID: "user-1", Email: "blader@example.com", Username: "blader_one",
		PasswordHash: "x", Role: domain.RoleParticipant,
	}); err != nil {
		t.Fatalf("user: %v", err)
	}
	reg, err := st.CreateRegistration(ctx, domain.Registration{
		ID: "reg-1", EventID: ev.ID, UserID: "user-1",
		Status: domain.RegStatusRegistered, ProofCode: "TESTCODE1",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	return st, ev, reg
}

// Deck-size behaviour: the event format (1G/3G/…) caps uploads and confirm
// requires exactly that many beys.
func TestDeckSize3G_ConfirmRequiresThreeBeys(t *testing.T) {
	st, _, reg := seedCheckinDeck(t, 3)
	svc := newSvc(st)
	ctx := context.Background()
	b, r, bit := ids(t, st)
	in := BeyInput{BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG()}

	for i := 0; i < 2; i++ {
		if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, in); err != nil {
			t.Fatalf("submit bey %d: %v", i+1, err)
		}
	}
	got, err := st.GetRegistrationByID(ctx, reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RegStatusSubmitted {
		t.Fatalf("status = %q, want submitted after first bey", got.Status)
	}

	// 2 of 3 beys is NOT a full deck → confirm must refuse (AC-D17).
	if _, err := svc.Confirm(ctx, reg.ID); !errors.Is(err, domain.ErrBeyCountMismatch) {
		t.Fatalf("confirm with 2/3 beys err = %v, want ErrBeyCountMismatch", err)
	}

	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, in); err != nil {
		t.Fatalf("submit bey 3: %v", err)
	}
	// A full deck now confirms.
	if _, err := svc.Confirm(ctx, reg.ID); err != nil {
		t.Fatalf("confirm with full deck: %v", err)
	}
}

func TestDeckSize3G_FourthBeyRejected(t *testing.T) {
	st, _, reg := seedCheckinDeck(t, 3)
	svc := newSvc(st)
	ctx := context.Background()
	b, r, bit := ids(t, st)
	in := BeyInput{BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG()}

	for i := 0; i < 3; i++ {
		if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, in); err != nil {
			t.Fatalf("submit bey %d: %v", i+1, err)
		}
	}
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, in); !errors.Is(err, domain.ErrDeckFull) {
		t.Fatalf("4th bey err = %v, want ErrDeckFull", err)
	}
	beys, err := svc.ListOwnBeys(ctx, "user-1", reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(beys) != 3 {
		t.Fatalf("stored beys = %d, want 3", len(beys))
	}
}

func TestDeckSize1G_DefaultSingleBeyBehaviour(t *testing.T) {
	st, _, reg := seedCheckinDeck(t, 0) // 0 → stored event is 1G
	svc := newSvc(st)
	ctx := context.Background()
	ev, _ := st.GetEvent(ctx, reg.EventID)
	if ev.DeckSize != 1 {
		t.Fatalf("deck size = %d, want 1", ev.DeckSize)
	}
	submitOne(t, svc, reg.ID)
	// A second bey on a 1G event is a full deck.
	b, r, bit := ids(t, st)
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG(),
	}); !errors.Is(err, domain.ErrDeckFull) {
		t.Fatalf("2nd bey err = %v, want ErrDeckFull", err)
	}
	if _, err := svc.Confirm(ctx, reg.ID); err != nil {
		t.Fatalf("confirm single-bey deck: %v", err)
	}
}

// Admin capture on an incomplete deck can fill the remaining slots, but not
// overflow a full one.
func TestDeckSize3G_AdminCaptureFillsDeck(t *testing.T) {
	st, _, reg := seedCheckinDeck(t, 3)
	svc := newSvc(st)
	ctx := context.Background()
	b, r, bit := ids(t, st)
	in := BeyInput{BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG()}

	// Participant submits one; admin captures the other two.
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, in); err != nil {
		t.Fatalf("participant submit: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.CaptureBey(ctx, reg.ID, "", in); err != nil {
			t.Fatalf("admin capture %d: %v", i+1, err)
		}
	}
	// Deck is now full → admin cannot add a 4th.
	if _, err := svc.CaptureBey(ctx, reg.ID, "", in); !errors.Is(err, domain.ErrDeckFull) {
		t.Fatalf("overflow capture err = %v, want ErrDeckFull", err)
	}
	if _, err := svc.Confirm(ctx, reg.ID); err != nil {
		t.Fatalf("confirm full deck: %v", err)
	}
}
