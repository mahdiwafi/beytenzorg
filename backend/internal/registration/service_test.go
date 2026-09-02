package registration

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

var seedCounter int

func seedSeasonAndEvent(t *testing.T, st store.Store, status domain.EventStatus) (domain.Season, domain.Event) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	seedCounter++
	n := seedCounter
	seasonName := "2026-" + strconv.Itoa(n)
	evName := "Blaze Cup " + strconv.Itoa(n)
	sn, err := st.CreateSeason(ctx, domain.Season{
		ID: "season-" + seasonName, Name: seasonName,
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(200 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("seed season: %v", err)
	}
	ev, err := st.CreateEvent(ctx, domain.Event{
		ID: "event-" + evName, SeasonID: sn.ID, Name: evName, Date: now.Add(48 * time.Hour),
		Status: status, PriceIDR: 50000,
	})
	if err != nil {
		t.Fatalf("seed event: %v", err)
	}
	return sn, ev
}

func newTestService(t *testing.T) (store.Store, *Service) {
	t.Helper()
	st := store.NewMemoryStore()
	return st, NewService(st)
}

// AC-R3.1 (service): registering for an open event creates a registered
// registration with a unique proof code.
func TestAC_R3_1_Service_RegisterOpenEvent(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)

	reg, err := svc.Register(context.Background(), "user-1", ev.ID)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg.Status != domain.RegStatusRegistered {
		t.Fatalf("status = %q, want registered", reg.Status)
	}
	if reg.ProofCode == "" {
		t.Fatal("expected a proof code to be generated")
	}

	other, err := svc.Register(context.Background(), "user-2", ev.ID)
	if err != nil {
		t.Fatalf("second register: %v", err)
	}
	if reg.ProofCode == other.ProofCode {
		t.Fatalf("proof codes must be unique, both = %q", reg.ProofCode)
	}
}

// AC-R2.3 (service): a draft (or closed) event refuses registration.
func TestAC_R2_3_Service_DraftEventRefused(t *testing.T) {
	st, svc := newTestService(t)
	_, draft := seedSeasonAndEvent(t, st, domain.EventStatusDraft)

	_, err := svc.Register(context.Background(), "user-1", draft.ID)
	if !errors.Is(err, domain.ErrEventNotOpen) {
		t.Fatalf("draft event: got %v, want ErrEventNotOpen", err)
	}

	_, closed := seedSeasonAndEvent(t, st, domain.EventStatusClosed)
	_, err = svc.Register(context.Background(), "user-2", closed.ID)
	if !errors.Is(err, domain.ErrEventNotOpen) {
		t.Fatalf("closed event: got %v, want ErrEventNotOpen", err)
	}
}

// AC-R3.2 (service): a second registration for the same event+user conflicts.
func TestAC_R3_2_Service_DuplicateRefused(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)

	svc.Register(context.Background(), "user-1", ev.ID)
	_, err := svc.Register(context.Background(), "user-1", ev.ID)
	if !errors.Is(err, domain.ErrAlreadyRegistered) {
		t.Fatalf("duplicate: got %v, want ErrAlreadyRegistered", err)
	}
}

// AC-R3.3 / AC-R3.4 (service): proof code hidden until confirmed, visible after.
func TestAC_R3_3_And_R3_4_ProofHiddenUntilConfirmed(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	reg, err := svc.Register(context.Background(), "user-1", ev.ID)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// Before confirmation the code is not shown (AC-R3.3).
	view, err := svc.OwnRegistration(context.Background(), "user-1", reg.ID)
	if err != nil {
		t.Fatalf("own registration: %v", err)
	}
	if view.ShowProof {
		t.Fatal("expected proof hidden before confirmation")
	}

	// Simulate the admin confirmation step (R5 wires the HTTP path later).
	now := time.Now().UTC()
	reg.Status = domain.RegStatusConfirmed
	reg.ConfirmedAt = &now
	if err := st.UpdateRegistration(context.Background(), reg); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	view, err = svc.OwnRegistration(context.Background(), "user-1", reg.ID)
	if err != nil {
		t.Fatalf("own registration after confirm: %v", err)
	}
	if !view.ShowProof {
		t.Fatal("expected proof visible after confirmation")
	}
}

// Ownership: one participant cannot read another's registration.
func TestRegistrationOwnershipHidden(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	reg, _ := svc.Register(context.Background(), "user-1", ev.ID)

	_, err := svc.OwnRegistration(context.Background(), "user-2", reg.ID)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-user read: got %v, want ErrNotFound", err)
	}
}
