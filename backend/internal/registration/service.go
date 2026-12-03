// Package registration implements SPEC R3 — registering for an event and the
// proof code lifecycle. The code is generated at registration and shown from
// then on (D58): that QR is what the admin scans at the desk to open the
// registration for the check and payment, so it has to exist before the admin
// confirms, not after — and since the deck is optional, the deck cannot be what
// gates it.
package registration

import (
	"context"
	"errors"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// ManagerAuthorizer is the family service's narrow surface (R15/D108). Keeping
// it an interface avoids a package cycle and lets tests that do not use a
// family keep the old owner-only rules.
type ManagerAuthorizer interface {
	IsActiveManagerOf(ctx context.Context, managerID, memberID string) (bool, error)
}

// Service contains the registration use-cases of SPEC R3.
type Service struct {
	st       store.Store
	now      func() time.Time
	families ManagerAuthorizer
}

func NewService(st store.Store, families ...ManagerAuthorizer) *Service {
	s := &Service{st: st, now: time.Now}
	if len(families) > 0 {
		s.families = families[0]
	}
	return s
}

// View is a registration joined with its event, plus whether the proof code is
// visible to the participant yet (SPEC R3.2: from registration onward — D58)
// and the owner's username, which the desk QR is labelled with (D62): a code
// with no name on it cannot answer "is this the right player?".
type View struct {
	Registration domain.Registration
	Event        domain.Event
	ShowProof    bool
	Username     string
	// OwnerID is the account the registration belongs to. For a family
	// manager's Family card it is what distinguishes the rows; it is never a
	// replacement for the owner's own view of the registration.
	OwnerID string
	// CanMarkLate is the server's answer to "may this card show the late
	// button right now?" (D99): registered/submitted, not yet marked, and the
	// club calendar says today is the event date. The UI never decides this.
	CanMarkLate bool
	// CanMarkAtDesk is the same answer for the "I'm at the desk" button (D107):
	// the player is inside [event.date−2h, event.date+3h], the event is live,
	// and the desk has not verified them.
	CanMarkAtDesk bool
}

// proofCodeLen is the length of the desk code; it shares its alphabet with the
// event join code (id.CodeChars), so the two read the same on a phone.
const proofCodeLen = 8

func newProofCode() string { return id.Code(proofCodeLen) }

// Register signs the participant up for an open event (AC-R3.1) and refuses
// duplicates (AC-R3.2) and draft/closed events (AC-R2.3).
func (s *Service) Register(ctx context.Context, userID, eventID string) (domain.Registration, error) {
	return s.RegisterAs(ctx, userID, userID, eventID)
}

// RegisterAs lets a family manager register an active member (R15.6). The
// member is still the registration's owner; the manager is only the actor, and
// is recorded in created_by_user_id when the two differ.
func (s *Service) RegisterAs(ctx context.Context, actorID, userID, eventID string) (domain.Registration, error) {
	if actorID != userID {
		ok, err := s.canManage(ctx, actorID, userID)
		if err != nil {
			return domain.Registration{}, err
		}
		if !ok {
			return domain.Registration{}, domain.ErrNotFound
		}
	}
	// R1.8 — a disabled account cannot register, even holding a token issued
	// before the disable: the switch has to mean something to the one caller
	// who is already signed in (D60's honest limit is only that it cannot
	// pre-empt a token, not that it cannot stop this).
	if u, err := s.st.GetUserByID(ctx, userID); err == nil && u.DisabledAt != nil {
		return domain.Registration{}, domain.ErrAccountDisabled
	}
	ev, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return domain.Registration{}, err
	}
	if ev.Status != domain.EventStatusOpen {
		return domain.Registration{}, domain.ErrEventNotOpen
	}

	existing, err := s.st.GetRegistrationByEventUser(ctx, eventID, userID)
	if err == nil {
		if existing.Status != domain.RegStatusCancelled {
			return domain.Registration{}, domain.ErrAlreadyRegistered
		}
		// A cancelled registration may register again: reactivate the same row.
		return s.activate(ctx, existing, actorID)
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.Registration{}, err
	}

	base := domain.Registration{
		ID: id.New(), EventID: eventID, UserID: userID,
		Status: domain.RegStatusRegistered, CreatedAt: s.now().UTC(),
	}
	if actorID != userID {
		base.CreatedByUserID = actorID
	}
	for i := 0; i < 10; i++ {
		base.ProofCode = newProofCode()
		created, err := s.st.CreateRegistration(ctx, base)
		if err == nil {
			return created, nil
		}
		if !errors.Is(err, domain.ErrProofCodeTaken) {
			return domain.Registration{}, err
		}
	}
	return domain.Registration{}, domain.ErrInvalidInput
}

// activate re-issues a new proof code for a previously cancelled registration.
func (s *Service) activate(ctx context.Context, r domain.Registration, actorID string) (domain.Registration, error) {
	for i := 0; i < 10; i++ {
		r.Status = domain.RegStatusRegistered
		r.ProofCode = newProofCode()
		r.AdminNote = ""
		r.ConfirmedAt = nil
		r.AttendanceByUserID = ""
		if actorID != r.UserID {
			r.CreatedByUserID = actorID
		} else {
			r.CreatedByUserID = ""
		}
		err := s.st.UpdateRegistrationIfStatus(ctx, r, []domain.RegistrationStatus{domain.RegStatusCancelled})
		if err == nil {
			return r, nil
		}
		if errors.Is(err, domain.ErrRegistrationChanged) {
			return domain.Registration{}, domain.ErrAlreadyRegistered
		}
		if !errors.Is(err, domain.ErrProofCodeTaken) {
			return domain.Registration{}, err
		}
	}
	return domain.Registration{}, domain.ErrInvalidInput
}

// OwnRegistration returns one of the caller's registrations (AC-R3.3/R3.4).
// Requests for another participant's registration behave as not-found.
func (s *Service) OwnRegistration(ctx context.Context, userID, regID string) (View, error) {
	r, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return View{}, err
	}
	if r.UserID != userID {
		return View{}, domain.ErrNotFound
	}
	return s.view(ctx, r, "")
}

// ViewFor returns a registration to its owner or to that account's active
// family manager (R15.6). An unauthorized caller sees not-found, never a hint
// that the registration exists.
func (s *Service) ViewFor(ctx context.Context, actorID, regID string) (View, error) {
	r, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return View{}, err
	}
	if r.UserID != actorID {
		ok, err := s.canManage(ctx, actorID, r.UserID)
		if err != nil {
			return View{}, err
		}
		if !ok {
			return View{}, domain.ErrNotFound
		}
	}
	return s.view(ctx, r, "")
}

// ListForUser is the manager-side read of one member's live registrations. The
// caller (the API handler) has already checked that the actor manages them.
func (s *Service) ListForUser(ctx context.Context, userID string) ([]View, error) {
	return s.ListOwn(ctx, userID)
}

// ListOwn returns the participant's registrations for events that are not
// completed (D81). They all belong to one account, so the username the desk
// card is labelled with (D62) is read once rather than per row.
func (s *Service) ListOwn(ctx context.Context, userID string) ([]View, error) {
	regs, err := s.st.ListRegistrationsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	name := ""
	if u, err := s.st.GetUserByID(ctx, userID); err == nil {
		name = u.Username
	}
	out := make([]View, 0, len(regs))
	for _, r := range regs {
		v, err := s.view(ctx, r, name)
		if err != nil {
			return nil, err
		}
		// D81 — a finished event is history: it disappears from My
		// registrations and from the events list together. The registration
		// itself is untouched, so the admin views, the desk and the match
		// history still resolve it.
		if v.Event.Status == domain.EventStatusCompleted {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// view builds the participant-facing view of one registration. name is the
// owner's username when the caller already has it (ListOwn reads it once);
// empty means look it up.
func (s *Service) view(ctx context.Context, r domain.Registration, name string) (View, error) {
	ev, err := s.st.GetEvent(ctx, r.EventID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return View{}, err
	}
	if name == "" {
		if u, err := s.st.GetUserByID(ctx, r.UserID); err == nil {
			name = u.Username
		}
	}
	return View{
		Registration: r, Event: ev, ShowProof: showProof(r.Status), Username: name, OwnerID: r.UserID,
		CanMarkLate:   s.canMarkLate(r, ev),
		CanMarkAtDesk: s.canMarkAtDesk(r, ev),
	}, nil
}

// clubZone is the league's calendar. WIB is UTC+7 with no daylight saving, so a
// fixed zone is exact and does not depend on the host's tzdata (D99).
var clubZone = time.FixedZone("WIB", 7*60*60)

func sameClubDay(a, b time.Time) bool {
	ay, am, ad := a.In(clubZone).Date()
	by, bm, bd := b.In(clubZone).Date()
	return ay == by && am == bm && ad == bd
}

// canMarkLate is the whole rule for the participant's own late button: the
// registration is still pre-desk, nothing has been marked yet, the event is
// live, and today is the event's date in the club's timezone.
func (s *Service) canMarkLate(r domain.Registration, ev domain.Event) bool {
	switch r.Status {
	case domain.RegStatusRegistered, domain.RegStatusSubmitted:
	default:
		return false
	}
	if r.CheckinMark != "" || r.AtDesk() {
		return false
	}
	if ev.Status != domain.EventStatusOpen && ev.Status != domain.EventStatusClosed {
		return false
	}
	return sameClubDay(ev.Date, s.now())
}

// The at-desk button is an absolute-time window around the event start (D107),
// not a calendar day: two hours before through three hours after. Event.Date is
// a full timestamp, so no timezone conversion is involved; the comparison is
// between instants.
const (
	atDeskOpenBefore = 2 * time.Hour
	atDeskOpenAfter  = 3 * time.Hour
)

// canMarkAtDesk is the whole rule for the participant's arrival signal. It is
// open to a row the desk still has to press — pre-desk, or a late-marked player
// who is confirmed but has not paid — and closes as soon as the desk verifies
// them. The at-desk press never changes the mark or the fee.
func (s *Service) canMarkAtDesk(r domain.Registration, ev domain.Event) bool {
	if r.AtDesk() || r.CheckinMark == domain.MarkVerified {
		return false
	}
	switch r.Status {
	case domain.RegStatusRegistered, domain.RegStatusSubmitted:
	case domain.RegStatusConfirmed, domain.RegStatusAddedToBracket:
		// A late arrival is verified but still owes the fee. Coming to the desk
		// is exactly the moment to signal (D102/D107); an ordinary Verified row
		// has nothing left to signal.
		if r.CheckinMark != domain.MarkArrivingLate {
			return false
		}
	default:
		return false
	}
	if ev.Status != domain.EventStatusOpen && ev.Status != domain.EventStatusClosed {
		return false
	}
	now := s.now()
	return !now.Before(ev.Date.Add(-atDeskOpenBefore)) && !now.After(ev.Date.Add(atDeskOpenAfter))
}

// MarkAtDesk records the participant's "I'm at the desk" arrival signal
// (D107). It is owner-only and one-press-only; it deliberately leaves status,
// checkin_mark and payment untouched, because the desk still verifies the
// player and collects the fee at the table.
func (s *Service) MarkAtDesk(ctx context.Context, userID, regID string) (View, error) {
	return s.MarkAtDeskAs(ctx, userID, regID)
}

// MarkAtDeskAs lets the owner or an active family manager signal arrival
// (R15.6). The manager is recorded in attendance_by_user_id; the registration
// still belongs to the member.
func (s *Service) MarkAtDeskAs(ctx context.Context, actorID, regID string) (View, error) {
	r, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return View{}, err
	}
	if r.UserID != actorID {
		ok, err := s.canManage(ctx, actorID, r.UserID)
		if err != nil {
			return View{}, err
		}
		if !ok {
			return View{}, domain.ErrNotFound
		}
		r.AttendanceByUserID = actorID
	}
	ev, err := s.st.GetEvent(ctx, r.EventID)
	if err != nil {
		return View{}, err
	}
	if !s.canMarkAtDesk(r, ev) {
		return View{}, domain.ErrAtDeskClosed
	}
	now := s.now().UTC()
	r.AtDeskAt = &now
	// R5.12 — the row may have been verified while the player was pressing; a
	// stale write would undo the verification and its bracket id.
	for attempt := 0; ; attempt++ {
		// The guard is the exact status that was read: this press only records
		// the arrival, so a confirmation that landed meanwhile must survive.
		err := s.st.UpdateRegistrationIfStatus(ctx, r, []domain.RegistrationStatus{r.Status})
		if err == nil {
			return s.view(ctx, r, "")
		}
		if !errors.Is(err, domain.ErrRegistrationChanged) || attempt > 0 {
			return View{}, err
		}
		fresh, readErr := s.st.GetRegistrationByID(ctx, regID)
		if readErr != nil {
			return View{}, readErr
		}
		if !s.canMarkAtDesk(fresh, ev) {
			return View{}, domain.ErrAtDeskClosed
		}
		r = fresh
		if r.UserID != actorID {
			r.AttendanceByUserID = actorID
		}
		r.AtDeskAt = &now
	}
}

// MarkArrivingLate lets the owner flag themselves as not-yet-arrived (D99).
// The desk's Verified press later upgrades the mark (R5.3); this never marks
// anyone paid or verified, and never touches another player's row.
func (s *Service) MarkArrivingLate(ctx context.Context, userID, regID string) (View, error) {
	return s.MarkArrivingLateAs(ctx, userID, regID)
}

// MarkArrivingLateAs is the manager-aware counterpart of the D99 press. The
// window rules are identical; only the actor check widens to an active family
// manager.
func (s *Service) MarkArrivingLateAs(ctx context.Context, actorID, regID string) (View, error) {
	r, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return View{}, err
	}
	if r.UserID != actorID {
		ok, err := s.canManage(ctx, actorID, r.UserID)
		if err != nil {
			return View{}, err
		}
		if !ok {
			return View{}, domain.ErrNotFound
		}
		r.AttendanceByUserID = actorID
	}
	ev, err := s.st.GetEvent(ctx, r.EventID)
	if err != nil {
		return View{}, err
	}
	if !s.canMarkLate(r, ev) {
		return View{}, domain.ErrLateMarkClosed
	}
	// R5.12 — a mark written from a stale row could undo a desk press that
	// landed while this request was in flight.
	for attempt := 0; ; attempt++ {
		r.CheckinMark = domain.MarkArrivingLate
		err := s.st.UpdateRegistrationIfStatus(ctx, r, []domain.RegistrationStatus{r.Status})
		if err == nil {
			return s.view(ctx, r, "")
		}
		if !errors.Is(err, domain.ErrRegistrationChanged) || attempt > 0 {
			return View{}, err
		}
		fresh, readErr := s.st.GetRegistrationByID(ctx, regID)
		if readErr != nil {
			return View{}, readErr
		}
		if !s.canMarkLate(fresh, ev) {
			return View{}, domain.ErrLateMarkClosed
		}
		r = fresh
		if r.UserID != actorID {
			r.AttendanceByUserID = actorID
		}
	}
}

// canManage is the single family-authorization gate for registration and
// attendance actions. It is false when no family authorizer is wired in.
func (s *Service) canManage(ctx context.Context, actorID, ownerID string) (bool, error) {
	if s.families == nil {
		return false, nil
	}
	return s.families.IsActiveManagerOf(ctx, actorID, ownerID)
}

// Cancel marks a registration cancelled on behalf of its owner or an active
// family manager (R15.6). Only a pre-desk row may be cancelled: once the desk
// has confirmed and/or bracketed a player, cancellation would desynchronise the
// bracket and RP, so it is refused.
func (s *Service) Cancel(ctx context.Context, actorID, regID string) (View, error) {
	r, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return View{}, err
	}
	if r.UserID != actorID {
		ok, err := s.canManage(ctx, actorID, r.UserID)
		if err != nil {
			return View{}, err
		}
		if !ok {
			return View{}, domain.ErrNotFound
		}
	}
	if r.Status != domain.RegStatusRegistered && r.Status != domain.RegStatusSubmitted {
		return View{}, domain.ErrNotCancellable
	}
	r.Status = domain.RegStatusCancelled
	// R5.12 — a desk that confirmed in the same moment keeps the player in: the
	// cancel write is conditional on the row still being pre-desk.
	for attempt := 0; ; attempt++ {
		err := s.st.UpdateRegistrationIfStatus(ctx, r, []domain.RegistrationStatus{
			domain.RegStatusRegistered, domain.RegStatusSubmitted,
		})
		if err == nil {
			return s.view(ctx, r, "")
		}
		if !errors.Is(err, domain.ErrRegistrationChanged) || attempt > 0 {
			return View{}, err
		}
		fresh, readErr := s.st.GetRegistrationByID(ctx, regID)
		if readErr != nil {
			return View{}, readErr
		}
		if fresh.Status != domain.RegStatusRegistered && fresh.Status != domain.RegStatusSubmitted {
			return View{}, domain.ErrNotCancellable
		}
		r = fresh
		r.Status = domain.RegStatusCancelled
	}
}

// showProof reports whether the participant may see their desk QR. The deck can
// no longer be the gate (D58): it is optional, so a player who declares nothing
// would have no code to show at the desk. The code is therefore on the card from
// the moment the registration exists — the scan is how the desk check starts,
// and the deck is only the thing being checked. A cancelled registration has
// nothing to show.
func showProof(s domain.RegistrationStatus) bool {
	return s != domain.RegStatusCancelled
}
