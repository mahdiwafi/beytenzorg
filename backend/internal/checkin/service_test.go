package checkin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/catalog"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

func validPNG() []byte {
	return []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
}

func seedParts(t *testing.T, st store.Store) {
	t.Helper()
	if err := catalog.Seed(context.Background(), st); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
}

func partID(t *testing.T, st store.Store, typ domain.PartType) string {
	t.Helper()
	parts, err := st.ListParts(context.Background())
	if err != nil {
		t.Fatalf("list parts: %v", err)
	}
	for _, p := range parts {
		if p.Type == typ && p.Enabled {
			return p.ID
		}
	}
	t.Fatalf("no enabled part of type %s", typ)
	return ""
}

func ids(t *testing.T, st store.Store) (blade, ratchet, bit string) {
	t.Helper()
	return partID(t, st, domain.PartTypeBlade),
		partID(t, st, domain.PartTypeRatchet),
		partID(t, st, domain.PartTypeBit)
}

// seedCheckin seeds an open event, a participant, and a registered row.
func seedCheckin(t *testing.T) (store.Store, domain.Event, domain.Registration) {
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
		ID: "event-1", SeasonID: sn.ID, Name: "Blaze Cup", Date: now.Add(48 * time.Hour),
		Status: domain.EventStatusOpen, PriceIDR: 50000,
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

func newSvc(st store.Store, opts ...Option) *Service {
	return NewService(st, opts...)
}

func submitOne(t *testing.T, svc *Service, regID string) domain.Bey {
	t.Helper()
	st := svc.st
	b, r, bit := ids(t, st)
	bey, err := svc.SubmitBey(context.Background(), "user-1", regID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG(),
	})
	if err != nil {
		t.Fatalf("submit bey: %v", err)
	}
	return bey
}

// AC-R4.1: uploading a valid photo + valid parts moves the registration to
// `submitted` and stores the bey.
func TestAC_R4_1_SubmitBeySubmitsRegistration(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	bey := submitOne(t, svc, reg.ID)

	beys, err := svc.ListOwnBeys(context.Background(), "user-1", reg.ID)
	if err != nil || len(beys) != 1 {
		t.Fatalf("stored beys = %d (err %v), want 1", len(beys), err)
	}
	if beys[0].ID != bey.ID || beys[0].ContentType != "image/png" {
		t.Fatalf("bey mismatch: %+v", beys[0])
	}
	got, err := st.GetRegistrationByID(context.Background(), reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RegStatusSubmitted {
		t.Fatalf("status = %q, want submitted", got.Status)
	}
}

// AC-R4.2: an unknown catalog part id or a non-image upload is rejected with
// ErrPartUnavailable/ErrInvalidImage and the status is unchanged.
func TestAC_R4_2_InvalidPartAndPhotoRejected(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	_, r, bit := ids(t, st)
	ctx := context.Background()

	// Unknown blade id.
	_, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID: "does-not-exist", RatchetID: r, BitID: bit, Photo: validPNG(),
	})
	if !errors.Is(err, domain.ErrPartUnavailable) {
		t.Fatalf("unknown part: got %v, want ErrPartUnavailable", err)
	}

	// Non-image upload with valid parts.
	b, _, _ := ids(t, st)
	_, err = svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit, Photo: []byte("not an image at all..."),
	})
	if !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("bad image: got %v, want ErrInvalidImage", err)
	}

	// Oversized image is rejected too.
	_, err = svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit, Photo: make([]byte, maxImageBytes+1),
	})
	if !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("oversized: got %v, want ErrInvalidImage", err)
	}

	// Disabled part (AC-R7.2) behaves like an unavailable part.
	parts, _ := st.ListParts(ctx)
	var chosen domain.BeyPart
	for _, p := range parts {
		if p.Type == domain.PartTypeRatchet {
			chosen = p
			break
		}
	}
	chosen.Enabled = false
	if err := st.UpdatePart(ctx, chosen); err != nil {
		t.Fatal(err)
	}
	_, err = svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID: b, RatchetID: chosen.ID, BitID: bit, Photo: validPNG(),
	})
	if !errors.Is(err, domain.ErrPartUnavailable) {
		t.Fatalf("disabled part: got %v, want ErrPartUnavailable", err)
	}

	got, err := st.GetRegistrationByID(ctx, reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RegStatusRegistered {
		t.Fatalf("status changed to %q, want unchanged registered", got.Status)
	}
}

// Ownership: a different participant cannot upload to another's registration.
func TestSubmitBey_OwnershipHidden(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	b, r, bit := ids(t, st)
	_, err := svc.SubmitBey(context.Background(), "other-user", reg.ID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG(),
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

// AC-R5.1: an admin can read the submitted photo + parts detail.
func TestAC_R5_1_AdminDetailShowsBeys(t *testing.T) {
	st, ev, reg := seedCheckin(t)
	svc := newSvc(st)
	submitOne(t, svc, reg.ID)

	d, err := svc.AdminDetail(context.Background(), reg.ID)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if d.Event.ID != ev.ID || len(d.Beys) != 1 {
		t.Fatalf("detail wrong: %+v", d)
	}
	if d.Beys[0].BladeName == "" || d.Beys[0].Source != domain.BeySourceParticipant {
		t.Fatalf("meta wrong: %+v", d.Beys[0])
	}
}

// AC-R5.2: confirming without a bey photo returns ErrBeyRequired, unchanged.
func TestAC_R5_2_ConfirmRequiresPhoto(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	_, err := svc.Confirm(context.Background(), reg.ID)
	if !errors.Is(err, domain.ErrBeyRequired) {
		t.Fatalf("got %v, want ErrBeyRequired", err)
	}
	got, _ := st.GetRegistrationByID(context.Background(), reg.ID)
	if got.Status != domain.RegStatusRegistered {
		t.Fatalf("status changed: %q", got.Status)
	}
}

// AC-R5.3: request retake keeps `submitted` and attaches the note.
func TestAC_R5_3_RetakeAttachesNote(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	submitOne(t, svc, reg.ID)

	got, err := svc.Retake(context.Background(), reg.ID, "photo is blurry")
	if err != nil {
		t.Fatalf("retake: %v", err)
	}
	if got.Status != domain.RegStatusSubmitted || got.AdminNote != "photo is blurry" {
		t.Fatalf("retake result wrong: %+v", got)
	}

	// Retake only makes sense while submitted (e.g. after a confirm it fails).
	confirm, err := svc.Confirm(context.Background(), reg.ID)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if _, err := svc.Retake(context.Background(), reg.ID, "again"); !errors.Is(err, domain.ErrBeyNotEditable) {
		t.Fatalf("retake after confirm: got %v, want ErrBeyNotEditable (confirm=%v)", err, confirm.Status)
	}
}

// AC-R5.1 + AC-R5.4: confirm sets `confirmed` and records the WhatsApp send
// with photo, username, event and parts.
func TestAC_R5_4_ConfirmSendsWhatsAppRecord(t *testing.T) {
	st, ev, reg := seedCheckin(t)
	rec := &Recorder{}
	svc := newSvc(st, WithSender(rec))
	submitOne(t, svc, reg.ID)

	got, err := svc.Confirm(context.Background(), reg.ID)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if got.Status != domain.RegStatusConfirmed || got.ConfirmedAt == nil {
		t.Fatalf("confirm result wrong: %+v", got)
	}
	sends := rec.Sends()
	if len(sends) != 1 {
		t.Fatalf("whatsapp sends = %d, want 1", len(sends))
	}
	s := sends[0]
	if s.Username != "blader_one" || s.EventName != ev.Name || s.ProofCode != reg.ProofCode {
		t.Fatalf("send metadata wrong: %+v", s)
	}
	if len(s.Photos) != 1 || len(s.Setups) != 1 || s.Setups[0].Blade == "" {
		t.Fatalf("send must carry the photo + parts: %+v", s)
	}

	// A failing sender never blocks confirmation.
	st2, _, reg2 := seedCheckin(t)
	svc2 := newSvc(st2, WithSender(failSender{}), WithLogf(func(string, ...any) {}))
	submitOne(t, svc2, reg2.ID)
	if _, err := svc2.Confirm(context.Background(), reg2.ID); err != nil {
		t.Fatalf("confirm with failing sender should not error, got %v", err)
	}
	check, _ := st2.GetRegistrationByID(context.Background(), reg2.ID)
	if check.Status != domain.RegStatusConfirmed {
		t.Fatalf("status = %q, want confirmed", check.Status)
	}
}

// Capture: an admin may photograph the bey themselves (even before the
// participant submits) and then confirm.
func TestCaptureBeyAdminPhoto(t *testing.T) {
	st, _, reg := seedCheckin(t) // status registered, no participant photo
	svc := newSvc(st)
	b, r, bit := ids(t, st)
	bey, err := svc.CaptureBey(context.Background(), reg.ID, "", BeyInput{
		BladeID: b, RatchetID: r, BitID: bit, Photo: validPNG(),
	})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if bey.Source != domain.BeySourceAdmin {
		t.Fatalf("source = %q, want admin", bey.Source)
	}
	got, _ := st.GetRegistrationByID(context.Background(), reg.ID)
	if got.Status != domain.RegStatusSubmitted {
		t.Fatalf("status after capture = %q, want submitted", got.Status)
	}
	if _, err := svc.Confirm(context.Background(), reg.ID); err != nil {
		t.Fatalf("confirm after capture: %v", err)
	}
}
