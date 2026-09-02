// Package checkin implements SPEC R4 (participant bey photo + parts submission)
// and R5 (admin confirmation: verify + mark paid, request retake, or capture
// the photo themselves), plus the WhatsApp record forward on confirm.
package checkin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

const (
	// maxImageBytes caps a single bey photo (AC-R4.2).
	maxImageBytes = 5 << 20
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

// BeyInput is a raw bey submission (parts by catalog id + photo bytes).
type BeyInput struct {
	BladeID, RatchetID, BitID string
	Photo                     []byte
	ContentType               string // from the upload; may be ignored in favour of sniffing
}

// QueueItem is one registration in the admin's per-event review queue (R5.1).
type QueueItem struct {
	Registration domain.Registration
	Event        domain.Event
	Username     string
	UserEmail    string
	BeyCount     int
	HasPhoto     bool
}

// BeyMeta is a bey's public metadata (part ids/names, source) — the photo bytes
// are served separately through the authenticated /photo endpoint.
type BeyMeta struct {
	ID          string
	BladeID     string
	RatchetID   string
	BitID       string
	BladeName   string
	RatchetName string
	BitName     string
	Source      domain.BeySource
	ContentType string
	CreatedAt   time.Time
}

// AdminDetailView is everything an admin sees for one registration (R5.1).
type AdminDetailView struct {
	Registration domain.Registration
	Event        domain.Event
	Username     string
	UserEmail    string
	Beys         []BeyMeta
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

// SubmitBey lets the participant upload one bey (photo + Blade/Ratchet/Bit)
// for their own registration (AC-R4.1). The registration moves to `submitted`
// the first time a bey is stored.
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
	ct, err := s.validateBey(ctx, in)
	if err != nil {
		return domain.Bey{}, err
	}
	b := domain.Bey{
		ID: id.New(), RegistrationID: reg.ID,
		BladeID: in.BladeID, RatchetID: in.RatchetID, BitID: in.BitID,
		Photo: in.Photo, ContentType: ct,
		Source: domain.BeySourceParticipant, CreatedAt: s.now().UTC(),
	}
	created, err := s.st.CreateBey(ctx, b)
	if err != nil {
		return domain.Bey{}, err
	}
	if reg.Status == domain.RegStatusRegistered {
		reg.Status = domain.RegStatusSubmitted
		if err := s.st.UpdateRegistration(ctx, reg); err != nil {
			return domain.Bey{}, err
		}
	}
	return created, nil
}

// ListOwnBeys returns the beys a participant has attached to their own
// registration (metadata; photos are fetched via BeyPhoto).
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
// beys while the registration is still editable. Removing the last bey reverts
// the registration to `registered` so the admin cannot confirm an empty deck.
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
	if len(left) == 0 {
		reg.Status = domain.RegStatusRegistered
		return s.st.UpdateRegistration(ctx, reg)
	}
	return nil
}

// BeyPhoto returns a photo's bytes for the participant it belongs to or any
// admin. Everyone else sees not-found (no leak of registration existence).
func (s *Service) BeyPhoto(ctx context.Context, userID string, role domain.Role, beyID string) ([]byte, string, error) {
	b, err := s.st.GetBey(ctx, beyID)
	if err != nil {
		return nil, "", err
	}
	reg, err := s.st.GetRegistrationByID(ctx, b.RegistrationID)
	if err != nil {
		return nil, "", err
	}
	if reg.UserID != userID && role != domain.RoleAdmin {
		return nil, "", domain.ErrNotFound
	}
	return b.Photo, b.ContentType, nil
}

// Confirm transitions a registration with at least one bey photo to
// `confirmed` and forwards the record to the WhatsApp adapter. WhatsApp
// failures are logged, never fatal (AC-R5.1/5.2/5.4).
func (s *Service) Confirm(ctx context.Context, regID string) (domain.Registration, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Registration{}, err
	}
	beys, err := s.st.ListBeysByRegistration(ctx, reg.ID)
	if err != nil {
		return domain.Registration{}, err
	}
	if len(beys) == 0 {
		return domain.Registration{}, domain.ErrBeyRequired // AC-R5.2
	}
	if reg.Status != domain.RegStatusRegistered && reg.Status != domain.RegStatusSubmitted {
		return domain.Registration{}, domain.ErrBeyNotEditable
	}
	// The event's format dictates the deck size; confirm requires a full deck.
	deck, err := s.deckSize(ctx, reg)
	if err != nil {
		return domain.Registration{}, err
	}
	if len(beys) != deck {
		return domain.Registration{}, fmt.Errorf("this event is %dG — exactly %d beys must be registered, found %d: %w",
			deck, deck, len(beys), domain.ErrBeyCountMismatch)
	}
	now := s.now().UTC()
	reg.Status = domain.RegStatusConfirmed
	reg.ConfirmedAt = &now
	if err := s.st.UpdateRegistration(ctx, reg); err != nil {
		return domain.Registration{}, err
	}
	s.forward(ctx, reg, beys)
	return reg, nil
}

// Retake attaches an admin note asking the participant to resubmit a photo
// (AC-R5.3). The registration stays `submitted`.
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
		note = "Retake requested — please upload a clearer photo of your bey."
	}
	reg.AdminNote = note
	if err := s.st.UpdateRegistration(ctx, reg); err != nil {
		return domain.Registration{}, err
	}
	return reg, nil
}

// CaptureBey attaches or corrects a bey photo/parts on the admin's own device
// (SPEC R5.2). When beyID is empty a new admin-source bey is stored; otherwise
// the existing bey's parts/photo are replaced. A registration captured while
// still `registered` becomes `submitted` and therefore confirmable.
func (s *Service) CaptureBey(ctx context.Context, regID, beyID string, in BeyInput) (domain.Bey, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Bey{}, err
	}
	if reg.Status != domain.RegStatusRegistered && reg.Status != domain.RegStatusSubmitted {
		return domain.Bey{}, domain.ErrBeyNotEditable
	}
	ct, err := s.validateBey(ctx, in)
	if err != nil {
		return domain.Bey{}, err
	}
	base := domain.Bey{
		RegistrationID: reg.ID,
		BladeID:        in.BladeID, RatchetID: in.RatchetID, BitID: in.BitID,
		Photo: in.Photo, ContentType: ct,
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
	base.ID = existing.ID
	if err := s.st.UpdateBey(ctx, base); err != nil {
		return domain.Bey{}, err
	}
	base.Source = existing.Source
	base.CreatedAt = existing.CreatedAt
	return base, s.becomeSubmitted(ctx, reg)
}

func (s *Service) becomeSubmitted(ctx context.Context, reg domain.Registration) error {
	if reg.Status == domain.RegStatusRegistered {
		reg.Status = domain.RegStatusSubmitted
		return s.st.UpdateRegistration(ctx, reg)
	}
	return nil
}

// EventQueue builds the R5.1 review queue for one event, plus the event itself
// (so a queue with no registrations still renders the header).
func (s *Service) EventQueue(ctx context.Context, eventID string) ([]QueueItem, domain.Event, error) {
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
		item := QueueItem{Registration: r, Event: ev}
		if u, err := s.st.GetUserByID(ctx, r.UserID); err == nil {
			item.Username = u.Username
			item.UserEmail = u.Email
		}
		beys, err := s.st.ListBeysByRegistration(ctx, r.ID)
		if err != nil {
			return nil, domain.Event{}, err
		}
		item.BeyCount = len(beys)
		item.HasPhoto = len(beys) > 0
		out = append(out, item)
	}
	return out, ev, nil
}

// AdminDetail returns one registration plus its beys (metadata + part names).
func (s *Service) AdminDetail(ctx context.Context, regID string) (AdminDetailView, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return AdminDetailView{}, err
	}
	ev, err := s.st.GetEvent(ctx, reg.EventID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return AdminDetailView{}, err
	}
	beys, err := s.st.ListBeysByRegistration(ctx, reg.ID)
	if err != nil {
		return AdminDetailView{}, err
	}
	out := AdminDetailView{Registration: reg, Event: ev}
	if u, err := s.st.GetUserByID(ctx, reg.UserID); err == nil {
		out.Username = u.Username
		out.UserEmail = u.Email
	}
	for _, b := range beys {
		meta, err := s.toMeta(ctx, b)
		if err != nil {
			return AdminDetailView{}, err
		}
		out.Beys = append(out.Beys, meta)
	}
	return out, nil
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

// validateBey checks every part exists, is enabled and matches its slot, then
// normalizes the photo (AC-R4.2).
func (s *Service) validateBey(ctx context.Context, in BeyInput) (string, error) {
	for _, slot := range []struct {
		id  string
		typ domain.PartType
	}{
		{in.BladeID, domain.PartTypeBlade},
		{in.RatchetID, domain.PartTypeRatchet},
		{in.BitID, domain.PartTypeBit},
	} {
		p, err := s.st.GetPart(ctx, slot.id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return "", domain.ErrPartUnavailable
			}
			return "", err
		}
		if p.Type != slot.typ || !p.Enabled {
			return "", domain.ErrPartUnavailable
		}
	}
	return normalizeImage(in.Photo)
}

func (s *Service) forward(ctx context.Context, reg domain.Registration, beys []domain.Bey) {
	m := SendMessage{To: s.waTo, ProofCode: reg.ProofCode}
	if u, err := s.st.GetUserByID(ctx, reg.UserID); err == nil {
		m.Username = u.Username
	}
	if ev, err := s.st.GetEvent(ctx, reg.EventID); err == nil {
		m.EventName = ev.Name
	}
	for _, b := range beys {
		m.Photos = append(m.Photos, b.Photo)
		if meta, err := s.toMeta(ctx, b); err == nil {
			m.Setups = append(m.Setups, SetupLine{Blade: meta.BladeName, Ratchet: meta.RatchetName, Bit: meta.BitName})
		}
	}
	if err := s.wa.Send(ctx, m); err != nil {
		s.logf("whatsapp forward failed for registration %s: %v", reg.ID, err)
	}
}

func (s *Service) toMeta(ctx context.Context, b domain.Bey) (BeyMeta, error) {
	names, err := s.partNames(ctx, b.BladeID, b.RatchetID, b.BitID)
	if err != nil {
		return BeyMeta{}, err
	}
	return BeyMeta{
		ID: b.ID, BladeID: b.BladeID, RatchetID: b.RatchetID, BitID: b.BitID,
		BladeName: names[0], RatchetName: names[1], BitName: names[2],
		Source: b.Source, ContentType: b.ContentType, CreatedAt: b.CreatedAt,
	}, nil
}

func (s *Service) partNames(ctx context.Context, ids ...string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, idStr := range ids {
		p, err := s.st.GetPart(ctx, idStr)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Name)
	}
	return out, nil
}

// normalizeImage sniffs the magic bytes and caps the size (AC-R4.2). The
// browser-provided content type is not trusted.
func normalizeImage(data []byte) (string, error) {
	if len(data) == 0 || len(data) > maxImageBytes {
		return "", domain.ErrInvalidImage
	}
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return "image/png", nil
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg", nil
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "image/gif", nil
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp", nil
	default:
		return "", domain.ErrInvalidImage
	}
}
