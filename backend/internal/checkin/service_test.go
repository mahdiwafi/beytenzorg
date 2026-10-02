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

// submitOne declares one bey's parts (no photo — D18).
func submitOne(t *testing.T, svc *Service, regID string) domain.Bey {
	t.Helper()
	st := svc.st
	b, r, bit := ids(t, st)
	bey, err := svc.SubmitBey(context.Background(), "user-1", regID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit,
	})
	if err != nil {
		t.Fatalf("submit bey: %v", err)
	}
	return bey
}

// uploadDeck attaches the single deck photo as the participant (D18).
func uploadDeck(t *testing.T, svc *Service, regID string) {
	t.Helper()
	if err := svc.UploadDeckPhoto(context.Background(), "user-1", regID, validPNG()); err != nil {
		t.Fatalf("upload deck photo: %v", err)
	}
}

// adminDeck captures the deck photo on the admin's device (R5.2, D18).
func adminDeck(t *testing.T, svc *Service, regID string) {
	t.Helper()
	if err := svc.AdminDeckPhoto(context.Background(), regID, validPNG()); err != nil {
		t.Fatalf("admin deck photo: %v", err)
	}
}

// AC-R4.1: declaring a bey's valid parts (Blade/Ratchet/Bit) moves the
// registration to `submitted` and stores the bey. The deck photo is separate.
func TestAC_R4_1_SubmitBeySubmitsRegistration(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	bey := submitOne(t, svc, reg.ID)

	beys, err := svc.ListOwnBeys(context.Background(), "user-1", reg.ID)
	if err != nil || len(beys) != 1 {
		t.Fatalf("stored beys = %d (err %v), want 1", len(beys), err)
	}
	if beys[0].ID != bey.ID {
		t.Fatalf("bey mismatch: %+v", beys[0])
	}
	got, err := st.GetRegistrationByID(context.Background(), reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RegStatusSubmitted {
		t.Fatalf("status = %q, want submitted", got.Status)
	}

	// Deck photo status starts false and flips after upload.
	has, err := svc.OwnDeckPhotoStatus(context.Background(), "user-1", reg.ID)
	if err != nil || has {
		t.Fatalf("deck photo before upload = %v (err %v), want false", has, err)
	}
	uploadDeck(t, svc, reg.ID)
	has, err = svc.OwnDeckPhotoStatus(context.Background(), "user-1", reg.ID)
	if err != nil || !has {
		t.Fatalf("deck photo after upload = %v (err %v), want true", has, err)
	}
}

// AC-R4.2: an unknown catalog part id is rejected with ErrPartUnavailable; a
// non-image or oversized deck-photo upload is rejected with ErrInvalidImage.
// Either way the status is unchanged.
func TestAC_R4_2_InvalidPartAndDeckPhotoRejected(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	_, r, bit := ids(t, st)
	ctx := context.Background()

	// Unknown blade id.
	_, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID: "does-not-exist", RatchetID: r, BitID: bit,
	})
	if !errors.Is(err, domain.ErrPartUnavailable) {
		t.Fatalf("unknown part: got %v, want ErrPartUnavailable", err)
	}

	// Disabled part (AC-R7.2) behaves like an unavailable part. Tested before
	// any bey lands: on a 1G event the deck-full check would otherwise fire
	// before part validation.
	b, _, _ := ids(t, st)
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
		BladeID: b, RatchetID: chosen.ID, BitID: bit,
	})
	if !errors.Is(err, domain.ErrPartUnavailable) {
		t.Fatalf("disabled part: got %v, want ErrPartUnavailable", err)
	}

	// A valid bey submit passes; the image checks live on the deck photo. Note
	// `r` was just disabled, so fetch a still-enabled ratchet.
	r2 := partID(t, st, domain.PartTypeRatchet)
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{BladeID: b, RatchetID: r2, BitID: bit}); err != nil {
		t.Fatalf("valid part submit: %v", err)
	}

	// Non-image deck-photo upload is rejected.
	err = svc.UploadDeckPhoto(ctx, "user-1", reg.ID, []byte("not an image at all..."))
	if !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("bad image: got %v, want ErrInvalidImage", err)
	}

	// Oversized image is rejected too.
	err = svc.UploadDeckPhoto(ctx, "user-1", reg.ID, make([]byte, maxImageBytes+1))
	if !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("oversized: got %v, want ErrInvalidImage", err)
	}

	got, err := st.GetRegistrationByID(ctx, reg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RegStatusSubmitted {
		t.Fatalf("status = %q, want unchanged submitted", got.Status)
	}
}

// Ownership: a different participant cannot declare beys on or upload a deck
// photo for another's registration.
func TestSubmitBeyAndDeckPhoto_OwnershipHidden(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	b, r, bit := ids(t, st)
	_, err := svc.SubmitBey(context.Background(), "other-user", reg.ID, BeyInput{
		BladeID: b, RatchetID: r, BitID: bit,
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("submit as other: got %v, want ErrNotFound", err)
	}
	if err := svc.UploadDeckPhoto(context.Background(), "other-user", reg.ID, validPNG()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deck photo as other: got %v, want ErrNotFound", err)
	}
	if _, _, err := svc.DeckPhoto(context.Background(), "other-user", domain.RoleParticipant, reg.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("fetch as other: got %v, want ErrNotFound", err)
	}
}

// AC-R5.1: an admin can read the submitted bey parts detail.
func TestAC_R5_1_AdminDetailShowsBeys(t *testing.T) {
	st, ev, reg := seedCheckin(t)
	svc := newSvc(st)
	submitOne(t, svc, reg.ID)
	uploadDeck(t, svc, reg.ID)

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
	if !d.HasDeckPhoto {
		t.Fatalf("admin detail must report the deck photo, got none")
	}
}

// AC-R5.2: confirming without any bey returns ErrBeyRequired; with beys but no
// deck photo returns ErrDeckPhotoRequired (D18). Both leave status unchanged.
func TestAC_R5_2_ConfirmRequiresBeyAndDeckPhoto(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	ctx := context.Background()

	// No beys at all.
	_, err := svc.Confirm(ctx, reg.ID)
	if !errors.Is(err, domain.ErrBeyRequired) {
		t.Fatalf("empty confirm: got %v, want ErrBeyRequired", err)
	}

	// Beys present but no deck photo yet.
	submitOne(t, svc, reg.ID)
	_, err = svc.Confirm(ctx, reg.ID)
	if !errors.Is(err, domain.ErrDeckPhotoRequired) {
		t.Fatalf("no-photo confirm: got %v, want ErrDeckPhotoRequired", err)
	}
	got, _ := st.GetRegistrationByID(ctx, reg.ID)
	if got.Status != domain.RegStatusSubmitted {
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
	uploadDeck(t, svc, reg.ID)
	confirm, err := svc.Confirm(context.Background(), reg.ID)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if _, err := svc.Retake(context.Background(), reg.ID, "again"); !errors.Is(err, domain.ErrBeyNotEditable) {
		t.Fatalf("retake after confirm: got %v, want ErrBeyNotEditable (confirm=%v)", err, confirm.Status)
	}
}

// AC-R5.1 + AC-R5.4: confirm sets `confirmed` and records the WhatsApp send
// with the one deck photo, username, event and every bey's parts.
func TestAC_R5_4_ConfirmSendsWhatsAppRecord(t *testing.T) {
	st, ev, reg := seedCheckin(t)
	rec := &Recorder{}
	svc := newSvc(st, WithSender(rec))
	submitOne(t, svc, reg.ID)
	uploadDeck(t, svc, reg.ID)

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
	// One deck photo + one setup line for the 1G deck (D18).
	if len(s.Photos) != 1 || len(s.Setups) != 1 || s.Setups[0].Blade == "" {
		t.Fatalf("send must carry the deck photo + parts: %+v", s)
	}

	// A failing sender never blocks confirmation.
	st2, _, reg2 := seedCheckin(t)
	svc2 := newSvc(st2, WithSender(failSender{}), WithLogf(func(string, ...any) {}))
	submitOne(t, svc2, reg2.ID)
	uploadDeck(t, svc2, reg2.ID)
	if _, err := svc2.Confirm(context.Background(), reg2.ID); err != nil {
		t.Fatalf("confirm with failing sender should not error, got %v", err)
	}
	check, _ := st2.GetRegistrationByID(context.Background(), reg2.ID)
	if check.Status != domain.RegStatusConfirmed {
		t.Fatalf("status = %q, want confirmed", check.Status)
	}
}

// R5.2: an admin may declare a bey's parts themselves (even before the
// participant submits), capture the deck photo on their device, and confirm.
func TestAdminBeyAndDeckPhoto(t *testing.T) {
	st, _, reg := seedCheckin(t) // status registered, no participant upload
	svc := newSvc(st)
	b, r, bit := ids(t, st)
	bey, err := svc.AdminBey(context.Background(), reg.ID, "", BeyInput{
		BladeID: b, RatchetID: r, BitID: bit,
	})
	if err != nil {
		t.Fatalf("admin bey: %v", err)
	}
	if bey.Source != domain.BeySourceAdmin {
		t.Fatalf("source = %q, want admin", bey.Source)
	}
	got, _ := st.GetRegistrationByID(context.Background(), reg.ID)
	if got.Status != domain.RegStatusSubmitted {
		t.Fatalf("status after admin bey = %q, want submitted", got.Status)
	}
	// Parts alone don't confirm — the deck photo is required too.
	if _, err := svc.Confirm(context.Background(), reg.ID); !errors.Is(err, domain.ErrDeckPhotoRequired) {
		t.Fatalf("confirm before deck photo err = %v, want ErrDeckPhotoRequired", err)
	}
	adminDeck(t, svc, reg.ID)
	if _, err := svc.Confirm(context.Background(), reg.ID); err != nil {
		t.Fatalf("confirm after admin bey + deck photo: %v", err)
	}
}

// R5.5: the proof code on the participant's QR resolves to their registration,
// forgiving case and stray spaces — the desk also types it by hand when a
// screen is unreadable.
func TestAdminDetailByProof(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	ctx := context.Background()

	for _, code := range []string{"TESTCODE1", "testcode1", "  testcode1  "} {
		d, err := svc.AdminDetailByProof(ctx, code)
		if err != nil {
			t.Fatalf("resolve %q: %v", code, err)
		}
		if d.Registration.ID != reg.ID {
			t.Fatalf("resolve %q gave %s, want %s", code, d.Registration.ID, reg.ID)
		}
	}
	if _, err := svc.AdminDetailByProof(ctx, "NOSUCH99"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown code = %v, want ErrNotFound", err)
	}
	if _, err := svc.AdminDetailByProof(ctx, "   "); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("blank code = %v, want ErrInvalidInput", err)
	}
}
