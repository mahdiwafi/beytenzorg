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

// D81 — a completed event is hidden from My registrations. The row itself is
// kept: only the participant-facing list filters it, so the admin queue, the
// desk and the match history still resolve the registration.
func TestD81_ListOwnHidesCompletedEvents(t *testing.T) {
	st, svc := newTestService(t)
	ctx := context.Background()
	_, open := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	_, done := seedSeasonAndEvent(t, st, domain.EventStatusCompleted)

	for i, ev := range []domain.Event{open, done} {
		if _, err := st.CreateRegistration(ctx, domain.Registration{
			ID: "reg-" + strconv.Itoa(i), EventID: ev.ID, UserID: "user-1",
			Status: domain.RegStatusRegistered, ProofCode: "PROOF-" + strconv.Itoa(i),
		}); err != nil {
			t.Fatalf("seed registration for %s: %v", ev.Name, err)
		}
	}

	views, err := svc.ListOwn(ctx, "user-1")
	if err != nil {
		t.Fatalf("list own: %v", err)
	}
	if len(views) != 1 || views[0].Event.ID != open.ID {
		t.Fatalf("ListOwn = %+v, want only the open event", views)
	}

	// The completed event's registration is still there for the admin/desk.
	if _, err := st.GetRegistrationByID(ctx, "reg-1"); err != nil {
		t.Fatalf("completed registration should still resolve: %v", err)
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

// AC-R3.3 (service): the proof code is shown from the moment the registration
// exists, through `submitted`, `confirmed` and `added_to_bracket` (D58) — the
// deck is optional, so it cannot be the gate, and the desk QR is what the admin
// scans to start the check in the first place.
func TestAC_R3_3_ProofFromRegistrationOnward(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	reg, err := svc.Register(context.Background(), "user-1", ev.ID)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// The card shows the code while the player has declared nothing at all.
	view, err := svc.OwnRegistration(context.Background(), "user-1", reg.ID)
	if err != nil {
		t.Fatalf("own registration: %v", err)
	}
	if !view.ShowProof {
		t.Fatal("expected proof visible from registration onward")
	}

	// Submitting a deck does not change that.
	reg.Status = domain.RegStatusSubmitted
	if err := st.UpdateRegistration(context.Background(), reg); err != nil {
		t.Fatalf("submit deck: %v", err)
	}
	view, err = svc.OwnRegistration(context.Background(), "user-1", reg.ID)
	if err != nil {
		t.Fatalf("own registration after submit: %v", err)
	}
	if !view.ShowProof {
		t.Fatal("expected proof visible once the deck is submitted")
	}

	// Confirmation keeps it visible.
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

	// A cancelled registration hides it again.
	reg.Status = domain.RegStatusCancelled
	if err := st.UpdateRegistration(context.Background(), reg); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	view, err = svc.OwnRegistration(context.Background(), "user-1", reg.ID)
	if err != nil {
		t.Fatalf("own registration after cancel: %v", err)
	}
	if view.ShowProof {
		t.Fatal("expected proof hidden once cancelled")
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

// D99 — the player may flag themselves as arriving late, but only on the event
// day and only before any desk mark. The server owns both halves of that rule.
func TestD99_SelfMarkArrivingLate(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "user-1", ev.ID)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// The day before the event the button is closed, even if a client calls.
	svc.now = func() time.Time { return ev.Date.Add(-24 * time.Hour) }
	v, err := svc.OwnRegistration(ctx, "user-1", reg.ID)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if v.CanMarkLate {
		t.Fatal("the late button must be closed before the event day")
	}
	if _, err := svc.MarkArrivingLate(ctx, "user-1", reg.ID); !errors.Is(err, domain.ErrLateMarkClosed) {
		t.Fatalf("early mark: err = %v, want ErrLateMarkClosed", err)
	}

	// On the event date it opens, and someone else cannot press it.
	svc.now = func() time.Time { return ev.Date }
	v, err = svc.OwnRegistration(ctx, "user-1", reg.ID)
	if err != nil {
		t.Fatalf("view on the day: %v", err)
	}
	if !v.CanMarkLate {
		t.Fatal("the late button must be open on the event day")
	}
	if _, err := svc.MarkArrivingLate(ctx, "user-2", reg.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other user's mark: err = %v, want ErrNotFound", err)
	}
	v, err = svc.MarkArrivingLate(ctx, "user-1", reg.ID)
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if v.Registration.CheckinMark != domain.MarkArrivingLate {
		t.Fatalf("mark = %q, want arriving_late", v.Registration.CheckinMark)
	}
	if v.CanMarkLate {
		t.Fatal("the button must close after the mark")
	}

	// A desk-verified row can never be pulled back to late by the player.
	verified := v.Registration
	verified.Status = domain.RegStatusConfirmed
	verified.CheckinMark = ""
	if err := st.UpdateRegistration(ctx, verified); err != nil {
		t.Fatalf("seed confirmed: %v", err)
	}
	if _, err := svc.MarkArrivingLate(ctx, "user-1", reg.ID); !errors.Is(err, domain.ErrLateMarkClosed) {
		t.Fatalf("mark after the desk: err = %v, want ErrLateMarkClosed", err)
	}
}

// D107 — "I'm at the desk" is an arrival signal in a fixed window around the
// event start. It is one press, owner-only, and never verifies or pays anyone.
func TestD107_MarkAtDesk(t *testing.T) {
	st, svc := newTestService(t)
	_, ev := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	ctx := context.Background()
	reg, err := svc.Register(ctx, "user-1", ev.ID)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	at := func(offset time.Duration) {
		svc.now = func() time.Time { return ev.Date.Add(offset) }
	}

	// Just outside the window on either side the button is closed, even if a
	// client calls the endpoint directly.
	at(-atDeskOpenBefore - time.Minute)
	v, err := svc.OwnRegistration(ctx, "user-1", reg.ID)
	if err != nil {
		t.Fatalf("view before window: %v", err)
	}
	if v.CanMarkAtDesk {
		t.Fatal("the at-desk button must be closed before the window")
	}
	if _, err := svc.MarkAtDesk(ctx, "user-1", reg.ID); !errors.Is(err, domain.ErrAtDeskClosed) {
		t.Fatalf("early at-desk mark: err = %v, want ErrAtDeskClosed", err)
	}
	at(atDeskOpenAfter + time.Minute)
	if _, err := svc.MarkAtDesk(ctx, "user-1", reg.ID); !errors.Is(err, domain.ErrAtDeskClosed) {
		t.Fatalf("late at-desk mark: err = %v, want ErrAtDeskClosed", err)
	}

	// Both boundaries are inclusive.
	at(atDeskOpenAfter)
	v, _ = svc.OwnRegistration(ctx, "user-1", reg.ID)
	if !v.CanMarkAtDesk {
		t.Fatal("the at-desk button must be open through event start + 3h")
	}
	at(-atDeskOpenBefore)
	v, _ = svc.OwnRegistration(ctx, "user-1", reg.ID)
	if !v.CanMarkAtDesk {
		t.Fatal("the at-desk button must be open from event start − 2h")
	}

	// Another account cannot press this registration.
	if _, err := svc.MarkAtDesk(ctx, "user-2", reg.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other user's mark: err = %v, want ErrNotFound", err)
	}

	want := ev.Date.Add(-atDeskOpenBefore).UTC()
	v, err = svc.MarkAtDesk(ctx, "user-1", reg.ID)
	if err != nil {
		t.Fatalf("mark at desk: %v", err)
	}
	if !v.Registration.AtDesk() || v.Registration.AtDeskAt == nil || !v.Registration.AtDeskAt.Equal(want) {
		t.Fatalf("at_desk_at = %v, want %v", v.Registration.AtDeskAt, want)
	}
	// The signal changes nothing the desk owns.
	if v.Registration.Status != domain.RegStatusRegistered || v.Registration.CheckinMark != "" ||
		v.Registration.PaymentSettled() {
		t.Fatalf("at-desk changed the registration: %+v", v.Registration)
	}
	if v.CanMarkAtDesk {
		t.Fatal("the button must close after the mark")
	}
	// Someone at the desk is no longer on the way.
	if v.CanMarkLate {
		t.Fatal("the late button must close once the player is at the desk")
	}
	if _, err := svc.MarkAtDesk(ctx, "user-1", reg.ID); !errors.Is(err, domain.ErrAtDeskClosed) {
		t.Fatalf("second at-desk mark: err = %v, want ErrAtDeskClosed", err)
	}

	// A verified row has nothing left to signal, even inside the window.
	verified, _ := svc.Register(ctx, "user-2", ev.ID)
	verified.Status = domain.RegStatusConfirmed
	verified.CheckinMark = domain.MarkVerified
	if err := st.UpdateRegistration(ctx, verified); err != nil {
		t.Fatalf("seed verified: %v", err)
	}
	if _, err := svc.MarkAtDesk(ctx, "user-2", verified.ID); !errors.Is(err, domain.ErrAtDeskClosed) {
		t.Fatalf("verified row: err = %v, want ErrAtDeskClosed", err)
	}

	// A late-arriving row is verified but unpaid, so the at-desk signal is
	// still open; it is exactly how the desk learns they have turned up.
	late, _ := svc.Register(ctx, "user-3", ev.ID)
	late.Status = domain.RegStatusConfirmed
	late.CheckinMark = domain.MarkArrivingLate
	if err := st.UpdateRegistration(ctx, late); err != nil {
		t.Fatalf("seed late: %v", err)
	}
	lateView, err := svc.MarkAtDesk(ctx, "user-3", late.ID)
	if err != nil {
		t.Fatalf("late row at desk: %v", err)
	}
	if !lateView.Registration.AwaitingDesk() || lateView.Registration.PaymentSettled() {
		t.Fatalf("late row after at-desk: %+v", lateView.Registration)
	}

	// A completed event closes the window regardless of the clock.
	_, done := seedSeasonAndEvent(t, st, domain.EventStatusOpen)
	doneReg, err := svc.Register(ctx, "user-4", done.ID)
	if err != nil {
		t.Fatalf("register for closing event: %v", err)
	}
	done.Status = domain.EventStatusCompleted
	if err := st.UpdateEvent(ctx, done); err != nil {
		t.Fatalf("complete event: %v", err)
	}
	svc.now = func() time.Time { return done.Date }
	if _, err := svc.MarkAtDesk(ctx, "user-4", doneReg.ID); !errors.Is(err, domain.ErrAtDeskClosed) {
		t.Fatalf("completed event: err = %v, want ErrAtDeskClosed", err)
	}
}
