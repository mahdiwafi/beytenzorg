// Package checkin implements SPEC R4 (participant declares each bey's parts and
// uploads ONE photo of the whole deck — D18) and R5 (admin confirmation: verify
// (verify, request retake, or record parts / capture the deck photo
// themselves), plus the WhatsApp record forward on confirm.
package checkin

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/media"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

const (
	// defaultWhatsAppTo is the "record" channel used before real credentials
	// exist (D8). Recipients are wired up later without code changes.
	defaultWhatsAppTo = "whatsapp-record"
)

// Service contains the check-in use-cases of R4/R5.
type Service struct {
	st   store.Store
	now  func() time.Time
	wa   Sender
	waTo string
	logf func(format string, args ...any)
}

// Option customizes the Service (used by tests and later real senders).
type Option func(*Service)

// WithSender installs a WhatsApp adapter (default: discard).
func WithSender(s Sender) Option { return func(sv *Service) { sv.wa = s } }

// WithRecipient sets the WhatsApp record target (default: whatsapp-record).
func WithRecipient(to string) Option { return func(sv *Service) { sv.waTo = to } }

// WithNow pins the clock (tests).
func WithNow(n func() time.Time) Option { return func(sv *Service) { sv.now = n } }

// WithLogf overrides the failure logger (tests keep output quiet).
func WithLogf(l func(format string, args ...any)) Option { return func(sv *Service) { sv.logf = l } }

// NewService wires the check-in Service.
func NewService(st store.Store, opts ...Option) *Service {
	sv := &Service{
		st: st, now: time.Now,
		wa: logSender{log: log.Printf}, waTo: defaultWhatsAppTo,
		logf: log.Printf,
	}
	for _, o := range opts {
		o(sv)
	}
	return sv
}

// BeyInput is a raw bey declaration (parts by catalog id). Beys carry no photo:
// the whole deck is photographed once on the registration (D18).
//
// Only BladeID and BitID are always set. ChipID/AssistBladeID make it a CX bey,
// OverBladeID is allowed only on a CX Expand (Metal) blade, and RatchetID is
// empty exactly when the blade is ratchet-integrated (D49).
type BeyInput struct {
	BladeID, ChipID, OverBladeID, AssistBladeID, RatchetID, BitID string
}

// QueueItem is one registration in the admin's per-event review queue (R5.1).
type QueueItem struct {
	Registration domain.Registration
	Event        domain.Event
	Username     string
	UserEmail    string
	BeyCount     int
	HasPhoto     bool // a deck photo exists (the single deck image)
}

// BeyMeta is a bey's public metadata (part ids/names, source).
type BeyMeta struct {
	ID              string
	BladeID         string
	RatchetID       string
	BitID           string
	ChipID          string
	OverBladeID     string
	AssistBladeID   string
	BladeName       string
	RatchetName     string
	BitName         string
	ChipName        string
	OverBladeName   string
	AssistBladeName string
	Source          domain.BeySource
	CreatedAt       time.Time
}

// AdminDetailView is everything an admin sees for one registration (R5.1).
type AdminDetailView struct {
	Registration domain.Registration
	Event        domain.Event
	Username     string
	UserEmail    string
	Beys         []BeyMeta
	HasDeckPhoto bool
}

// ListCatalog returns the active parts catalog (R7 seed + admin adds).
func (s *Service) ListCatalog(ctx context.Context) ([]domain.BeyPart, error) {
	return s.st.ListParts(ctx)
}

// AdminCreatePart adds a new Blade/Ratchet/Bit to the catalog (R7.1).
func (s *Service) AdminCreatePart(ctx context.Context, typ domain.PartType, name string) (domain.BeyPart, error) {
	name = strings.TrimSpace(name)
	switch typ {
	case domain.PartTypeBlade, domain.PartTypeRatchet, domain.PartTypeBit:
	default:
		return domain.BeyPart{}, domain.ErrInvalidInput
	}
	if name == "" {
		return domain.BeyPart{}, domain.ErrInvalidInput
	}
	p := domain.BeyPart{ID: id.New(), Type: typ, Name: name, Enabled: true, CreatedAt: s.now().UTC()}
	if err := s.st.CreatePart(ctx, p); err != nil {
		return domain.BeyPart{}, err
	}
	return p, nil
}

// SubmitBey lets the participant declare one bey (Blade/Ratchet/Bit) for their
// own registration (AC-R4.1). The registration moves to `submitted` the first
// time a bey is stored; the deck photo is uploaded separately (UploadDeckPhoto).
func (s *Service) SubmitBey(ctx context.Context, userID, regID string, in BeyInput) (domain.Bey, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Bey{}, err
	}
	if reg.UserID != userID {
		return domain.Bey{}, domain.ErrNotFound // never reveal other people's regs
	}
	if reg.Status != domain.RegStatusRegistered && reg.Status != domain.RegStatusSubmitted {
		return domain.Bey{}, domain.ErrBeyNotEditable
	}
	// The event's format (1G, 3G, …) caps how many beys may be added.
	deck, err := s.deckSize(ctx, reg)
	if err != nil {
		return domain.Bey{}, err
	}
	existing, err := s.st.ListBeysByRegistration(ctx, reg.ID)
	if err != nil {
		return domain.Bey{}, err
	}
	if len(existing) >= deck {
		return domain.Bey{}, domain.ErrDeckFull
	}
	if err := s.validateParts(ctx, in); err != nil {
		return domain.Bey{}, err
	}
	// A deck may not reuse a part across its beys (D51).
	if err := s.ensureDeckUnique(ctx, existing, in, ""); err != nil {
		return domain.Bey{}, err
	}
	b := domain.Bey{
		ID: id.New(), RegistrationID: reg.ID,
		BladeID: in.BladeID, ChipID: in.ChipID, OverBladeID: in.OverBladeID,
		AssistBladeID: in.AssistBladeID, RatchetID: in.RatchetID, BitID: in.BitID,
		Source: domain.BeySourceParticipant, CreatedAt: s.now().UTC(),
	}
	created, err := s.st.CreateBey(ctx, b)
	if err != nil {
		return domain.Bey{}, err
	}
	if reg.Status == domain.RegStatusRegistered {
		reg.Status = domain.RegStatusSubmitted
		// R5.12 — only while the row is still `registered`. A desk that verifies
		// in the same moment wins; the bey is already stored either way.
		_ = s.st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{domain.RegStatusRegistered})
	}
	return created, nil
}

// ListOwnBeys returns the beys a participant has attached to their own
// registration (parts metadata only — the deck photo is fetched separately).
func (s *Service) ListOwnBeys(ctx context.Context, userID, regID string) ([]domain.Bey, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return nil, err
	}
	if reg.UserID != userID {
		return nil, domain.ErrNotFound
	}
	return s.st.ListBeysByRegistration(ctx, reg.ID)
}

// DeleteOwnBey lets a participant remove one of their own (participant-source)
// beys while the registration is still editable. Removing the last bey (and
// having no deck photo either) reverts the registration to `registered`.
func (s *Service) DeleteOwnBey(ctx context.Context, userID, regID, beyID string) error {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return err
	}
	if reg.UserID != userID {
		return domain.ErrNotFound
	}
	if reg.Status != domain.RegStatusSubmitted {
		return domain.ErrBeyNotEditable
	}
	b, err := s.st.GetBey(ctx, beyID)
	if err != nil {
		return err
	}
	if b.RegistrationID != reg.ID || b.Source != domain.BeySourceParticipant {
		return domain.ErrNotFound
	}
	if err := s.st.DeleteBey(ctx, beyID); err != nil {
		return err
	}
	left, err := s.st.ListBeysByRegistration(ctx, reg.ID)
	if err != nil {
		return err
	}
	hasPhoto, err := s.st.RegistrationHasPhoto(ctx, reg.ID)
	if err != nil {
		return err
	}
	if len(left) == 0 && !hasPhoto {
		reg.Status = domain.RegStatusRegistered
		// R5.12 — a confirmed row is not dragged back to `registered` by a deck
		// edit that raced the desk.
		if err := s.st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{domain.RegStatusSubmitted}); err != nil &&
			!errors.Is(err, domain.ErrRegistrationChanged) {
			return err
		}
	}
	return nil
}

// OwnDeckPhotoStatus reports whether the participant's own registration has a
// deck photo yet (so the UI can show the upload control / preview).
func (s *Service) OwnDeckPhotoStatus(ctx context.Context, userID, regID string) (bool, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return false, err
	}
	if reg.UserID != userID {
		return false, domain.ErrNotFound
	}
	return s.st.RegistrationHasPhoto(ctx, reg.ID)
}

// UploadDeckPhoto lets the participant set (or replace, while editable) the
// single photo of their whole deck (D18). Setting it moves a `registered`
// registration to `submitted`.
func (s *Service) UploadDeckPhoto(ctx context.Context, userID, regID string, photo []byte) error {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return err
	}
	if reg.UserID != userID {
		return domain.ErrNotFound // never reveal other people's regs
	}
	if reg.Status != domain.RegStatusRegistered && reg.Status != domain.RegStatusSubmitted {
		return domain.ErrBeyNotEditable
	}
	ct, err := media.SniffImage(photo)
	if err != nil {
		return err
	}
	if err := s.st.SetRegistrationPhoto(ctx, reg.ID, photo, ct); err != nil {
		return err
	}
	return s.becomeSubmitted(ctx, reg)
}

// DeckPhoto returns the deck photo's bytes for its owner or any admin.
// Everyone else sees not-found (no leak of registration existence).
func (s *Service) DeckPhoto(ctx context.Context, userID string, role domain.Role, regID string) ([]byte, string, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return nil, "", err
	}
	if reg.UserID != userID && role != domain.RoleAdmin && role != domain.RoleStaff {
		return nil, "", domain.ErrNotFound
	}
	return s.st.RegistrationPhoto(ctx, reg.ID)
}

// AdminDeckPhoto stores an admin-captured photo of the deck on their device
// (SPEC R5.2). Replaces the participant's upload when one exists.
func (s *Service) AdminDeckPhoto(ctx context.Context, regID string, photo []byte) error {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return err
	}
	if reg.Status != domain.RegStatusRegistered && reg.Status != domain.RegStatusSubmitted {
		return domain.ErrBeyNotEditable
	}
	ct, err := media.SniffImage(photo)
	if err != nil {
		return err
	}
	if err := s.st.SetRegistrationPhoto(ctx, reg.ID, photo, ct); err != nil {
		return err
	}
	return s.becomeSubmitted(ctx, reg)
}

// Confirm verifies a registration at the desk and forwards the record to the
// WhatsApp adapter. The deck is **optional** (D58): no bey count and no photo
// are required, so a player who declared nothing verifies exactly as a full
// deck does (AC-R5.2). WhatsApp failures are logged, never fatal (AC-R5.1/5.4).
//
// mark is the desk button that was pressed (D55) — Verified or Arriving Late.
// Both mean verified, but only Verified settles the entry fee: an Arriving
// Late player is in the bracket as `(OTW)` and pays when they arrive (D102).
// The mark only ever moves upward (R5.3), so re-running the action is safe: an
// already-verified player stays verified even if a late press arrives, and the
// upgrade to Verified is what marks the fee paid.
func (s *Service) Confirm(ctx context.Context, regID string, mark domain.CheckinMark) (domain.Registration, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Registration{}, err
	}
	switch reg.Status {
	case domain.RegStatusRegistered, domain.RegStatusSubmitted:
		// The desk action itself: verify. The mark decides whether the fee is
		// settled — Verified pays, Arriving Late leaves it due (D102).
	case domain.RegStatusConfirmed, domain.RegStatusAddedToBracket:
		// Already verified — a re-scan can still upgrade the mark (R5.3), and
		// re-pressing the same one changes nothing.
		return s.upgradeMark(ctx, reg, mark)
	default:
		return domain.Registration{}, domain.ErrBeyNotEditable
	}
	beys, err := s.st.ListBeysByRegistration(ctx, reg.ID)
	if err != nil {
		return domain.Registration{}, err
	}
	now := s.now().UTC()
	reg.Status = domain.RegStatusConfirmed
	reg.CheckinMark = reg.CheckinMark.Upgrade(mark)
	reg.ConfirmedAt = &now
	// R5.12 — only while the row is still pre-desk. Two desks scanning the same
	// player used to both "win": the second write re-wrote the row it had read.
	// Losing the race is not an error here — it means somebody verified them, so
	// this press becomes the mark upgrade a re-scan is.
	err = s.st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{
		domain.RegStatusRegistered, domain.RegStatusSubmitted,
	})
	if errors.Is(err, domain.ErrRegistrationChanged) {
		fresh, readErr := s.st.GetRegistrationByID(ctx, regID)
		if readErr != nil {
			return domain.Registration{}, readErr
		}
		if fresh.Status == domain.RegStatusConfirmed || fresh.Status == domain.RegStatusAddedToBracket {
			return s.upgradeMark(ctx, fresh, mark)
		}
		return domain.Registration{}, err
	}
	if err != nil {
		return domain.Registration{}, err
	}
	s.forward(ctx, reg, beys)
	return reg, nil
}

// upgradeMark applies a desk press to a registration that is already verified
// (R5.3/AC-R5.6) — the late-list path. Only an upgrade is written, so a second
// scan of an arriving-late player gets them marked Verified, and nothing at all
// happens if the admin re-presses the mark they already have. The record is not
// forwarded again: verification already happened (R5.7).
func (s *Service) upgradeMark(ctx context.Context, reg domain.Registration, mark domain.CheckinMark) (domain.Registration, error) {
	for attempt := 0; attempt < 2; attempt++ {
		next := reg.CheckinMark.Upgrade(mark)
		if next == reg.CheckinMark {
			return reg, nil
		}
		reg.CheckinMark = next
		// The guard is the exact status that was read: this write only moves the
		// mark, so a row that became `added_to_bracket` meanwhile must not be
		// dragged back to `confirmed` by the stale copy.
		err := s.st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{reg.Status})
		if err == nil {
			return reg, nil
		}
		if !errors.Is(err, domain.ErrRegistrationChanged) {
			return domain.Registration{}, err
		}
		// Another press moved the row: apply the upgrade to what is there now.
		fresh, readErr := s.st.GetRegistrationByID(ctx, reg.ID)
		if readErr != nil {
			return domain.Registration{}, readErr
		}
		reg = fresh
	}
	return domain.Registration{}, domain.ErrRegistrationChanged
}

// Retake attaches an admin note asking the participant to resubmit a photo of
// the deck (AC-R5.3). The registration stays `submitted`.
func (s *Service) Retake(ctx context.Context, regID, note string) (domain.Registration, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Registration{}, err
	}
	if reg.Status != domain.RegStatusSubmitted {
		return domain.Registration{}, domain.ErrBeyNotEditable
	}
	note = strings.TrimSpace(note)
	if note == "" {
		note = "Retake requested — please upload a clearer photo of your whole deck."
	}
	reg.AdminNote = note
	// R5.12 — only while the row is still `submitted`; a desk press that landed
	// first is not overwritten by a note.
	err = s.st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{domain.RegStatusSubmitted})
	if errors.Is(err, domain.ErrRegistrationChanged) {
		fresh, readErr := s.st.GetRegistrationByID(ctx, regID)
		if readErr != nil {
			return domain.Registration{}, readErr
		}
		if fresh.Status != domain.RegStatusSubmitted {
			return domain.Registration{}, domain.ErrBeyNotEditable
		}
		return domain.Registration{}, err
	}
	if err != nil {
		return domain.Registration{}, err
	}
	return reg, nil
}

// AdminBey declares or corrects one bey's parts on the admin's own device
// (SPEC R5.2). When beyID is empty a new admin-source bey is stored; otherwise
// the existing bey's parts are replaced (its source is preserved). A
// registration edited while still `registered` becomes `submitted`.
func (s *Service) AdminBey(ctx context.Context, regID, beyID string, in BeyInput) (domain.Bey, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Bey{}, err
	}
	if reg.Status != domain.RegStatusRegistered && reg.Status != domain.RegStatusSubmitted {
		return domain.Bey{}, domain.ErrBeyNotEditable
	}
	if err := s.validateParts(ctx, in); err != nil {
		return domain.Bey{}, err
	}
	base := domain.Bey{
		RegistrationID: reg.ID,
		BladeID:        in.BladeID, ChipID: in.ChipID, OverBladeID: in.OverBladeID,
		AssistBladeID: in.AssistBladeID, RatchetID: in.RatchetID, BitID: in.BitID,
	}
	if beyID == "" {
		deck, err := s.deckSize(ctx, reg)
		if err != nil {
			return domain.Bey{}, err
		}
		existing, err := s.st.ListBeysByRegistration(ctx, reg.ID)
		if err != nil {
			return domain.Bey{}, err
		}
		if len(existing) >= deck {
			return domain.Bey{}, domain.ErrDeckFull
		}
		if err := s.ensureDeckUnique(ctx, existing, in, ""); err != nil {
			return domain.Bey{}, err
		}
		base.ID = id.New()
		base.Source = domain.BeySourceAdmin
		base.CreatedAt = s.now().UTC()
		created, err := s.st.CreateBey(ctx, base)
		if err != nil {
			return domain.Bey{}, err
		}
		return created, s.becomeSubmitted(ctx, reg)
	}
	existing, err := s.st.GetBey(ctx, beyID)
	if err != nil {
		return domain.Bey{}, err
	}
	if existing.RegistrationID != reg.ID {
		return domain.Bey{}, domain.ErrNotFound
	}
	deck, err := s.st.ListBeysByRegistration(ctx, reg.ID)
	if err != nil {
		return domain.Bey{}, err
	}
	if err := s.ensureDeckUnique(ctx, deck, in, beyID); err != nil {
		return domain.Bey{}, err
	}
	base.ID = existing.ID
	base.Source = existing.Source
	base.CreatedAt = existing.CreatedAt
	if err := s.st.UpdateBey(ctx, base); err != nil {
		return domain.Bey{}, err
	}
	return base, s.becomeSubmitted(ctx, reg)
}

func (s *Service) becomeSubmitted(ctx context.Context, reg domain.Registration) error {
	if reg.Status == domain.RegStatusRegistered {
		reg.Status = domain.RegStatusSubmitted
		// R5.12 — best effort: a desk press that landed first keeps its status.
		if err := s.st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{domain.RegStatusRegistered}); err != nil &&
			!errors.Is(err, domain.ErrRegistrationChanged) {
			return err
		}
	}
	return nil
}

// RegistrationCounts is the at-a-glance state of one event's sign-ups, shown on
// the desk's event card (D94). Cancelled rows are excluded from every count.
// Accepted includes verified players whether or not a bracket is linked yet;
// InBracket counts those whose Challonge participant id exists. Late is a
// subset of Accepted, not an additional bucket.
type RegistrationCounts struct {
	Registered int
	Accepted   int
	InBracket  int
	Late       int
}

// EventRegistrationCounts summarizes one event's live registrations (D94).
// The registration rows are already the desk's source of truth; this is a
// presentation count, not a new state.
func (s *Service) EventRegistrationCounts(ctx context.Context, eventID string) (RegistrationCounts, error) {
	regs, err := s.st.ListRegistrationsByEvent(ctx, eventID)
	if err != nil {
		return RegistrationCounts{}, err
	}
	var counts RegistrationCounts
	for _, r := range regs {
		if r.Status == domain.RegStatusCancelled {
			continue
		}
		counts.Registered++
		if r.Status == domain.RegStatusConfirmed || r.Status == domain.RegStatusAddedToBracket {
			counts.Accepted++
		}
		if r.ChallongeParticipantID != "" || r.Status == domain.RegStatusAddedToBracket {
			counts.InBracket++
		}
		if r.CheckinMark.ArrivingLate() {
			counts.Late++
		}
	}
	return counts, nil
}

// QueueFilter narrows the desk review queue (D100/D103/D107). Each value
// matches one of the state chips the desk works with: the desk's own late mark,
// a player's self-mark still awaiting verification, players who reported
// themselves at the desk, players already accepted, and players still waiting
// for a desk press.
type QueueFilter string

const (
	QueueAll      QueueFilter = ""
	QueueLate     QueueFilter = "late"
	QueueSelfLate QueueFilter = "self_late"
	QueueAtDesk   QueueFilter = "at_desk"
	QueueAccepted QueueFilter = "accepted"
	QueuePending  QueueFilter = "pending"
)

// queueQueryMatches reports whether the desk's search term appears in the
// player's username or proof code, ignoring case and surrounding spaces. Both
// are things the desk can see: the username on the screen and the code on the
// player's card (D105).
func queueQueryMatches(username, proofCode, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(username), q) ||
		strings.Contains(strings.ToLower(proofCode), q)
}

// ParseQueueFilter reads the queue's `?filter=` value. Unknown values are
// rejected by the handler rather than silently treated as "all".
func ParseQueueFilter(s string) (QueueFilter, error) {
	switch f := QueueFilter(strings.TrimSpace(s)); f {
	case QueueAll, QueueLate, QueueSelfLate, QueueAtDesk, QueueAccepted, QueuePending:
		return f, nil
	}
	return "", domain.ErrInvalidInput
}

// EventQueue builds the R5.1/R5.6 review queue for one event, plus the event
// itself (so a queue with no registrations still renders the header). The
// filter returns one of the desk's working sets (D103/D107): the desk's late
// marks, the self-marks still awaiting verification, players who pressed I'm at
// the desk and still await a press, accepted players, or players still waiting
// for a desk press. An optional query (D105) narrows the result to usernames or
// proof codes containing it, case-insensitively; the desk uses it to find the
// person in front of them without knowing which state they are in. Late players
// come first in the unfiltered queue, so the chase lists are also the top of
// the full one; the at-desk filter instead orders by arrival time.
func (s *Service) EventQueue(ctx context.Context, eventID string, filter QueueFilter, query string) ([]QueueItem, domain.Event, error) {
	ev, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return nil, domain.Event{}, err
	}
	regs, err := s.st.ListRegistrationsByEvent(ctx, eventID)
	if err != nil {
		return nil, domain.Event{}, err
	}
	out := make([]QueueItem, 0, len(regs))
	for _, r := range regs {
		switch filter {
		case QueueLate:
			// The desk's own late mark — a self-mark is its own filter and
			// still needs a verification press (D100).
			if !r.CheckinMark.ArrivingLate() || r.SelfLate() {
				continue
			}
		case QueueSelfLate:
			if !r.SelfLate() {
				continue
			}
		case QueueAtDesk:
			// The player's own arrival signal, still awaiting a desk press.
			// Verified rows drop out; a late-marked confirmed row stays until
			// the fee is settled and the desk presses Verified (D107).
			if !r.AwaitingDesk() {
				continue
			}
		case QueueAccepted:
			if r.Status != domain.RegStatusConfirmed && r.Status != domain.RegStatusAddedToBracket {
				continue
			}
		case QueuePending:
			if r.Status != domain.RegStatusRegistered && r.Status != domain.RegStatusSubmitted {
				continue
			}
		}
		item := QueueItem{Registration: r, Event: ev}
		if u, err := s.st.GetUserByID(ctx, r.UserID); err == nil {
			item.Username = u.Username
			item.UserEmail = u.Email
		}
		// The username is only known now, so the search runs after the state
		// filter and before the per-row deck reads. A non-matching row costs
		// one user lookup, not a bey list and photo check (D105).
		if !queueQueryMatches(item.Username, r.ProofCode, query) {
			continue
		}
		beys, err := s.st.ListBeysByRegistration(ctx, r.ID)
		if err != nil {
			return nil, domain.Event{}, err
		}
		item.BeyCount = len(beys)
		hasPhoto, err := s.st.RegistrationHasPhoto(ctx, r.ID)
		if err != nil {
			return nil, domain.Event{}, err
		}
		item.HasPhoto = hasPhoto
		out = append(out, item)
	}
	// The at-desk list is a physical queue: earliest arrival first. Everything
	// else keeps the desk's late-first order, stable so the store's own order
	// (creation order in Postgres) is kept among the players who are not
	// flagged.
	if filter == QueueAtDesk {
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i].Registration.AtDeskAt, out[j].Registration.AtDeskAt
			if a == nil || b == nil {
				return false
			}
			return a.Before(*b)
		})
		return out, ev, nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Registration.CheckinMark.ArrivingLate() && !out[j].Registration.CheckinMark.ArrivingLate()
	})
	return out, ev, nil
}

// AdminDetailByProof resolves the proof code a participant shows at the desk
// (R5.5) into the same detail view the review queue serves — so a scan lands
// the admin on the registration instead of asking them to scroll the queue for
// a username. The code is stored uppercase; case and stray spaces are forgiven
// because this is also typed by hand when a phone screen is unreadable.
func (s *Service) AdminDetailByProof(ctx context.Context, code string) (AdminDetailView, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return AdminDetailView{}, domain.ErrInvalidInput
	}
	reg, err := s.st.GetRegistrationByProofCode(ctx, code)
	if err != nil {
		return AdminDetailView{}, err
	}
	// The lookup already returned the row, so go straight to the detail — asking
	// GetRegistrationByID again here would be a second round trip for a row we
	// are holding (and this is the desk-scan path, where latency is the point).
	return s.adminDetailFor(ctx, reg)
}

// Registration returns one registration row. The desk uses it to compare the
// mark before and after a press — the "(OTW)" bracket name has to come off when
// Arriving Late becomes Verified.
func (s *Service) Registration(ctx context.Context, regID string) (domain.Registration, error) {
	return s.st.GetRegistrationByID(ctx, regID)
}

// AdminDetail returns one registration plus its beys (metadata + part names).
func (s *Service) AdminDetail(ctx context.Context, regID string) (AdminDetailView, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return AdminDetailView{}, err
	}
	return s.adminDetailFor(ctx, reg)
}

// adminDetailFor assembles the admin detail view from a registration the caller
// already has. The four side loads are independent, so they run concurrently:
// on the hosted stack each store call is a cross-region round trip to Postgres,
// and doing them one after another is what made a desk scan feel slow.
//
// Part names come from ONE catalog read indexed by id, rather than a GetPart per
// part — a 3G deck has nine parts, which used to be nine extra round trips.
func (s *Service) adminDetailFor(ctx context.Context, reg domain.Registration) (AdminDetailView, error) {
	var (
		ev       domain.Event
		beys     []domain.Bey
		names    map[string]string
		user     domain.User
		hasUser  bool
		hasPhoto bool
		evErr    error
		beysErr  error
		photoErr error
		namesErr error
	)
	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		ev, evErr = s.st.GetEvent(ctx, reg.EventID)
	}()
	go func() {
		defer wg.Done()
		beys, beysErr = s.st.ListBeysByRegistration(ctx, reg.ID)
	}()
	go func() {
		defer wg.Done()
		hasPhoto, photoErr = s.st.RegistrationHasPhoto(ctx, reg.ID)
	}()
	go func() {
		defer wg.Done()
		names, namesErr = s.catalogNames(ctx)
	}()
	go func() {
		defer wg.Done()
		// The account may be missing; that is not fatal (the detail view just
		// shows the registration without a username), matching the old flow.
		if u, err := s.st.GetUserByID(ctx, reg.UserID); err == nil {
			user, hasUser = u, true
		}
	}()
	wg.Wait()

	if evErr != nil && !errors.Is(evErr, domain.ErrNotFound) {
		return AdminDetailView{}, evErr
	}
	if beysErr != nil {
		return AdminDetailView{}, beysErr
	}
	if photoErr != nil {
		return AdminDetailView{}, photoErr
	}
	if namesErr != nil {
		return AdminDetailView{}, namesErr
	}
	out := AdminDetailView{Registration: reg, Event: ev, HasDeckPhoto: hasPhoto}
	if hasUser {
		out.Username = user.Username
		out.UserEmail = user.Email
	}
	for _, b := range beys {
		out.Beys = append(out.Beys, metaFrom(names, b))
	}
	return out, nil
}

// catalogNames reads the parts catalog once and indexes name by id, so a deck's
// parts resolve without a query per part.
func (s *Service) catalogNames(ctx context.Context) (map[string]string, error) {
	parts, err := s.st.ListParts(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(parts))
	for _, p := range parts {
		names[p.ID] = p.Name
	}
	return names, nil
}

// metaFrom builds one bey's view from an already-loaded catalog index.
func metaFrom(names map[string]string, b domain.Bey) BeyMeta {
	return BeyMeta{
		ID: b.ID, BladeID: b.BladeID, RatchetID: b.RatchetID, BitID: b.BitID,
		ChipID: b.ChipID, OverBladeID: b.OverBladeID, AssistBladeID: b.AssistBladeID,
		BladeName: names[b.BladeID], RatchetName: names[b.RatchetID], BitName: names[b.BitID],
		ChipName: names[b.ChipID], OverBladeName: names[b.OverBladeID],
		AssistBladeName: names[b.AssistBladeID],
		Source:          b.Source, CreatedAt: b.CreatedAt,
	}
}

// deckSize returns the number of beys the registration's event format requires.
// Stored 0 (legacy rows / direct seeds) is treated as 1G.
func (s *Service) deckSize(ctx context.Context, reg domain.Registration) (int, error) {
	ev, err := s.st.GetEvent(ctx, reg.EventID)
	if err != nil {
		return 0, err
	}
	if ev.DeckSize < 1 {
		return 1, nil
	}
	return ev.DeckSize, nil
}

// validateParts checks every part exists, is enabled, fills its slot, and that
// together they form one of the three legal bey shapes (AC-R4.2, R4.5). Photos
// are validated separately in internal/media.
func (s *Service) validateParts(ctx context.Context, in BeyInput) error {
	lookup := func(id string) (domain.BeyPart, error) {
		if id == "" {
			return domain.BeyPart{}, nil
		}
		p, err := s.st.GetPart(ctx, id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return domain.BeyPart{}, domain.ErrPartUnavailable
			}
			return domain.BeyPart{}, err
		}
		if !p.Enabled {
			return domain.BeyPart{}, domain.ErrPartUnavailable
		}
		return p, nil
	}

	blade, err := lookup(in.BladeID)
	if err != nil {
		return err
	}
	if in.BladeID == "" || !domain.IsBladeLike(blade.Type) {
		return domain.ErrPartUnavailable
	}
	bit, err := lookup(in.BitID)
	if err != nil {
		return err
	}
	if !domain.IsBitLike(bit.Type) {
		return domain.ErrPartUnavailable
	}
	chip, err := lookup(in.ChipID)
	if err != nil {
		return err
	}
	if chip.ID != "" && chip.Type != domain.PartTypeChip {
		return domain.ErrPartUnavailable
	}
	assist, err := lookup(in.AssistBladeID)
	if err != nil {
		return err
	}
	if assist.ID != "" && assist.Type != domain.PartTypeAssistBlade {
		return domain.ErrPartUnavailable
	}
	over, err := lookup(in.OverBladeID)
	if err != nil {
		return err
	}
	if over.ID != "" && over.Type != domain.PartTypeOverBlade {
		return domain.ErrPartUnavailable
	}
	ratchet, err := lookup(in.RatchetID)
	if err != nil {
		return err
	}
	// Turbo and Operate appear in the ratchet list too, because a player may
	// pick them from either side — but they are stored as the bit (D49).
	if ratchet.ID != "" && ratchet.Type != domain.PartTypeRatchet &&
		ratchet.Type != domain.PartTypeRatchetBit {
		return domain.ErrPartUnavailable
	}

	// Shape (D49). A ratchet-integrated blade is its own thing: it brings the
	// ratchet with it, so it takes no separate ratchet and is never CX.
	if blade.Type == domain.PartTypeRatchetBlade {
		if chip.ID != "" || assist.ID != "" || over.ID != "" || ratchet.ID != "" {
			return domain.ErrBeyComposition
		}
		return nil
	}
	cx := domain.IsCXBlade(blade.Type)
	if cx != (chip.ID != "" && assist.ID != "") {
		// CX blades need a chip and an assist blade; nothing else may have them.
		return domain.ErrBeyComposition
	}
	if cx && over.ID != "" && blade.Type != domain.PartTypeMetalBlade {
		return domain.ErrOverBladeNeedsExpand
	}
	// Which ratchet ends up on the bey: a ratchet-integrated bit brings its own,
	// so its slot stays empty — or repeats the same part (D49).
	ratchetName := ratchet.Name
	if bit.Type == domain.PartTypeRatchetBit {
		if ratchet.ID != "" && ratchet.ID != bit.ID {
			return domain.ErrBeyComposition
		}
		ratchetName = bit.Name
	} else if ratchet.ID == "" {
		return domain.ErrBeyComposition
	}
	// ClockMirage mates only with a Simple Type Ratchet (D52); a ratchet-
	// integrated bit carries a standard one, so it is refused as well.
	if domain.BladeNeedsSimpleRatchet(blade.Name) && !domain.IsSimpleRatchet(ratchetName) {
		return domain.ErrRatchetRestricted
	}
	return nil
}

// beyPartIDs lists the catalog ids a stored bey occupies, each once: a
// ratchet-integrated bit sits in both the ratchet and the bit slot but is one
// part, so it must not read as a self-collision.
func beyPartIDs(b domain.Bey) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range []string{b.BladeID, b.ChipID, b.OverBladeID, b.AssistBladeID, b.RatchetID, b.BitID} {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// ensureDeckUnique rejects a bey that reuses a part already declared in the same
// deck — a 3on3 deck is "three Beyblades with different parts" (D51). skipBeyID
// lets an admin edit an existing bey without it colliding with itself.
func (s *Service) ensureDeckUnique(ctx context.Context, existing []domain.Bey, in BeyInput, skipBeyID string) error {
	want := map[string]bool{}
	for _, id := range []string{in.BladeID, in.ChipID, in.OverBladeID, in.AssistBladeID, in.RatchetID, in.BitID} {
		if id != "" {
			want[id] = true
		}
	}
	dup := ""
	for _, b := range existing {
		if b.ID == skipBeyID {
			continue
		}
		for _, id := range beyPartIDs(b) {
			if want[id] {
				dup = id
				break
			}
		}
		if dup != "" {
			break
		}
	}
	if dup == "" {
		return nil
	}
	name := dup
	if names, err := s.catalogNames(ctx); err == nil {
		if n := names[dup]; n != "" {
			name = n
		}
	}
	return fmt.Errorf("%w: %s", domain.ErrPartRepeated, name)
}

func (s *Service) forward(ctx context.Context, reg domain.Registration, beys []domain.Bey) {
	m := SendMessage{To: s.waTo, ProofCode: reg.ProofCode}
	if u, err := s.st.GetUserByID(ctx, reg.UserID); err == nil {
		m.Username = u.Username
	}
	if ev, err := s.st.GetEvent(ctx, reg.EventID); err == nil {
		m.EventName = ev.Name
	}
	// Forward the one deck photo plus every declared bey's parts.
	if photo, _, err := s.st.RegistrationPhoto(ctx, reg.ID); err == nil {
		m.Photos = append(m.Photos, photo)
	} else if !errors.Is(err, domain.ErrNotFound) {
		s.logf("deck photo read failed for registration %s: %v", reg.ID, err)
	}
	// One catalog read for the whole deck, not a GetPart per part.
	if names, err := s.catalogNames(ctx); err == nil {
		for _, b := range beys {
			m.Setups = append(m.Setups, SetupLine{
				Chip: names[b.ChipID], Blade: names[b.BladeID], OverBlade: names[b.OverBladeID],
				AssistBlade: names[b.AssistBladeID], Ratchet: names[b.RatchetID], Bit: names[b.BitID],
			})
		}
	}
	if err := s.wa.Send(ctx, m); err != nil {
		s.logf("whatsapp forward failed for registration %s: %v", reg.ID, err)
	}
}
