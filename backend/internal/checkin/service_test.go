package checkin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/catalog"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/media"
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
	err = svc.UploadDeckPhoto(ctx, "user-1", reg.ID, make([]byte, media.MaxImageBytes+1))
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

// AC-R5.2 (D58): the deck is optional, so a registration with **nothing**
// declared — no beys, no photo — is verified at the desk exactly as a full deck
// is. Verification waits on nothing; only the Verified mark also settles the
// fee (D102).
func TestAC_R5_2_ConfirmNeedsNoDeck(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	ctx := context.Background()

	got, err := svc.Confirm(ctx, reg.ID, domain.MarkVerified)
	if err != nil {
		t.Fatalf("confirm with no deck at all: %v", err)
	}
	if got.Status != domain.RegStatusConfirmed || got.ConfirmedAt == nil {
		t.Fatalf("confirm result = %+v, want confirmed with a timestamp", got)
	}
	stored, _ := st.GetRegistrationByID(ctx, reg.ID)
	if stored.Status != domain.RegStatusConfirmed {
		t.Fatalf("stored status = %q, want confirmed", stored.Status)
	}
	// A confirmed registration is no longer editable at the participant's end.
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{}); !errors.Is(err, domain.ErrBeyNotEditable) {
		t.Fatalf("submit bey after confirm: got %v, want ErrBeyNotEditable", err)
	}
	// Pressing the mark again is not a second confirmation either — it verifies
	// nothing new and leaves the record alone (R5.3).
	again, err := svc.Confirm(ctx, reg.ID, domain.MarkVerified)
	if err != nil {
		t.Fatalf("re-confirm: %v", err)
	}
	if again.Status != domain.RegStatusConfirmed || again.CheckinMark != domain.MarkVerified {
		t.Fatalf("re-confirm changed the record: %+v", again)
	}
	if again.ConfirmedAt == nil || !again.ConfirmedAt.Equal(*got.ConfirmedAt) {
		t.Fatalf("re-confirm re-stamped confirmed_at: %v → %v", got.ConfirmedAt, again.ConfirmedAt)
	}
}

// AC-R5.3/AC-R5.6 (D55): the mark moves in the upgrade direction only. A player
// the desk verified as Arriving Late is flipped to Verified when they turn up —
// the status does not change — and a later Arriving Late press cannot undo it.
func TestAC_R5_6_MarkOnlyUpgrades(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	ctx := context.Background()

	got, err := svc.Confirm(ctx, reg.ID, domain.MarkArrivingLate)
	if err != nil {
		t.Fatalf("confirm arriving late: %v", err)
	}
	if got.CheckinMark != domain.MarkArrivingLate || got.Status != domain.RegStatusConfirmed {
		t.Fatalf("arriving-late confirm = %+v", got)
	}
	// D102 — arriving late is verified but not paid: the fee is collected when
	// the player reaches the desk.
	if got.PaymentSettled() {
		t.Fatal("arriving-late confirm must leave the entry fee due")
	}
	// The player turns up: the same registration comes back and is marked Verified.
	up, err := svc.Confirm(ctx, reg.ID, domain.MarkVerified)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if up.CheckinMark != domain.MarkVerified || up.Status != domain.RegStatusConfirmed {
		t.Fatalf("upgrade = %+v", up)
	}
	if !up.PaymentSettled() {
		t.Fatal("upgrading to Verified at the table must settle the fee")
	}
	// Already in the bracket by then (the desk action adds — R6.1): an upgrade
	// must not touch the status or mint a second participant.
	inBracket := up
	inBracket.Status = domain.RegStatusAddedToBracket
	inBracket.ChallongeParticipantID = "501"
	if err := st.UpdateRegistration(ctx, inBracket); err != nil {
		t.Fatalf("mark in bracket: %v", err)
	}
	if _, err := svc.Confirm(ctx, reg.ID, domain.MarkArrivingLate); err != nil {
		t.Fatalf("late press on a verified player: %v", err)
	}
	stored, _ := st.GetRegistrationByID(ctx, reg.ID)
	if stored.CheckinMark != domain.MarkVerified {
		t.Fatalf("mark downgraded to %q, want it to stay verified", stored.CheckinMark)
	}
	if stored.Status != domain.RegStatusAddedToBracket || stored.ChallongeParticipantID != "501" {
		t.Fatalf("upgrade disturbed the bracket link: %+v", stored)
	}
}

// AC-R5.6: the queue flags Arriving Late players, lists them first, and can be
// filtered to exactly them — the short list of people to chase.
func TestAC_R5_6_QueueFlagsAndFiltersLate(t *testing.T) {
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	ctx := context.Background()

	// A second registration on the same event, verified at the table.
	u := domain.User{ID: "user-2", Email: "two@example.com", Username: "blader_two", Role: domain.RoleParticipant}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	second, err := st.CreateRegistration(ctx, domain.Registration{
		ID: "reg-2", EventID: reg.EventID, UserID: u.ID, Status: domain.RegStatusRegistered,
		ProofCode: "SECOND01", CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatalf("create registration: %v", err)
	}
	if _, err := svc.Confirm(ctx, reg.ID, domain.MarkArrivingLate); err != nil {
		t.Fatalf("confirm late: %v", err)
	}
	if _, err := svc.Confirm(ctx, second.ID, domain.MarkVerified); err != nil {
		t.Fatalf("confirm verified: %v", err)
	}

	// D100 — a third player flags themselves late and the desk has not touched
	// the row: the same late mark, but still pre-desk and waiting on a press.
	self := domain.User{ID: "user-3", Email: "three@example.com", Username: "blader_three", Role: domain.RoleParticipant}
	if err := st.CreateUser(ctx, self); err != nil {
		t.Fatalf("create self user: %v", err)
	}
	selfReg, err := st.CreateRegistration(ctx, domain.Registration{
		ID: "reg-3", EventID: reg.EventID, UserID: self.ID, Status: domain.RegStatusRegistered,
		ProofCode: "THIRD001", CheckinMark: domain.MarkArrivingLate, CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatalf("create self registration: %v", err)
	}
	if !selfReg.SelfLate() {
		t.Fatal("a pre-desk player with the late mark must count as self-late")
	}

	all, _, err := svc.EventQueue(ctx, reg.EventID, QueueAll, "")
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("queue = %d rows, want 3", len(all))
	}
	if !all[0].Registration.CheckinMark.ArrivingLate() || !all[1].Registration.CheckinMark.ArrivingLate() {
		t.Fatalf("both late players should come first: %+v", all)
	}
	// D103 — each filter is one of the desk's working sets. `late` is the
	// desk's own mark only; the self-mark has its own list because it still
	// needs a verification press.
	late, _, err := svc.EventQueue(ctx, reg.EventID, QueueLate, "")
	if err != nil {
		t.Fatalf("filtered queue: %v", err)
	}
	if len(late) != 1 || late[0].Registration.ID != reg.ID {
		t.Fatalf("late queue = %+v, want just the desk-marked player", late)
	}
	needsVerify, _, err := svc.EventQueue(ctx, reg.EventID, QueueSelfLate, "")
	if err != nil {
		t.Fatalf("self-late queue: %v", err)
	}
	if len(needsVerify) != 1 || needsVerify[0].Registration.ID != selfReg.ID {
		t.Fatalf("self-late queue = %+v, want just the player awaiting verification", needsVerify)
	}
	accepted, _, err := svc.EventQueue(ctx, reg.EventID, QueueAccepted, "")
	if err != nil {
		t.Fatalf("accepted queue: %v", err)
	}
	if len(accepted) != 2 {
		t.Fatalf("accepted queue = %d rows, want the two confirmed players", len(accepted))
	}
	pending, _, err := svc.EventQueue(ctx, reg.EventID, QueuePending, "")
	if err != nil {
		t.Fatalf("pending queue: %v", err)
	}
	if len(pending) != 1 || pending[0].Registration.ID != selfReg.ID {
		t.Fatalf("pending queue = %+v, want just the unconfirmed registration", pending)
	}

	// D105 — the search finds a player by username or proof code, ignoring
	// case and surrounding spaces, and still respects an active filter.
	byName, _, err := svc.EventQueue(ctx, reg.EventID, QueueAll, "  BLADER_THREE ")
	if err != nil {
		t.Fatalf("username search: %v", err)
	}
	if len(byName) != 1 || byName[0].Registration.ID != selfReg.ID {
		t.Fatalf("username search = %+v, want blader_three", byName)
	}
	byCode, _, err := svc.EventQueue(ctx, reg.EventID, QueueAll, "second01")
	if err != nil {
		t.Fatalf("proof-code search: %v", err)
	}
	if len(byCode) != 1 || byCode[0].Registration.ID != second.ID {
		t.Fatalf("proof-code search = %+v, want the SECOND01 registration", byCode)
	}
	scoped, _, err := svc.EventQueue(ctx, reg.EventID, QueuePending, "blader_one")
	if err != nil {
		t.Fatalf("search within a filter: %v", err)
	}
	if len(scoped) != 0 {
		t.Fatalf("search within pending = %+v, want no rows (blader_one is confirmed)", scoped)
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
	confirm, err := svc.Confirm(context.Background(), reg.ID, domain.MarkVerified)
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

	got, err := svc.Confirm(context.Background(), reg.ID, domain.MarkVerified)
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
	if _, err := svc2.Confirm(context.Background(), reg2.ID, domain.MarkVerified); err != nil {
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
	// The deck photo is optional, so the admin's own bey is enough to confirm
	// once the player is at the desk (D58).
	if _, err := svc.Confirm(context.Background(), reg.ID, domain.MarkVerified); err != nil {
		t.Fatalf("confirm after admin bey: %v", err)
	}
	// An admin may still capture the photo of a deck the participant never
	// uploaded — for a player who brought one and cannot photograph it.
	st2, _, reg2 := seedCheckin(t)
	svc2 := newSvc(st2)
	adminDeck(t, svc2, reg2.ID)
	if _, err := svc2.Confirm(context.Background(), reg2.ID, domain.MarkVerified); err != nil {
		t.Fatalf("confirm after admin deck photo alone: %v", err)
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

// partNamed finds an enabled catalog part by slot and exact name.
func partNamed(t *testing.T, st store.Store, typ domain.PartType, name string) string {
	t.Helper()
	parts, err := st.ListParts(context.Background())
	if err != nil {
		t.Fatalf("list parts: %v", err)
	}
	for _, p := range parts {
		if p.Type == typ && p.Name == name {
			return p.ID
		}
	}
	t.Fatalf("no %s part named %q", typ, name)
	return ""
}

// AC-R4.5 / D49: the three bey shapes, and the two hand-known restrictions —
// an Over Blade needs an Expand (Metal) main blade, and ClockMirage only takes
// a Simple Type Ratchet (D52).
func TestCXComposition(t *testing.T) {
	ctx := context.Background()

	// The worked examples from the request, by part name.
	cx := func(t *testing.T, in BeyInput) error {
		st, _, reg := seedCheckin(t)
		svc := newSvc(st)
		_, err := svc.SubmitBey(ctx, "user-1", reg.ID, in)
		return err
	}
	expand := func(st store.Store) BeyInput {
		return BeyInput{
			ChipID:        partNamed(t, st, domain.PartTypeChip, "Bahamut"),
			BladeID:       partNamed(t, st, domain.PartTypeMetalBlade, "Blitz"),
			OverBladeID:   partNamed(t, st, domain.PartTypeOverBlade, "Break"),
			AssistBladeID: partNamed(t, st, domain.PartTypeAssistBlade, "Knuckle"),
			RatchetID:     partNamed(t, st, domain.PartTypeRatchet, "1-50"),
			BitID:         partNamed(t, st, domain.PartTypeBit, "Ignition"),
		}
	}

	// BahamutBlitz BK1-50I — a CX Expand, so the Over Blade is legal.
	st, _, reg := seedCheckin(t)
	svc := newSvc(st)
	bey := expand(st)
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, bey); err != nil {
		t.Fatalf("BahamutBlitz BK1-50I rejected: %v", err)
	}
	got, err := svc.ListOwnBeys(ctx, "user-1", reg.ID)
	if err != nil || len(got) != 1 {
		t.Fatalf("stored beys = %d (err %v), want 1", len(got), err)
	}
	if got[0].ChipID != bey.ChipID || got[0].OverBladeID != bey.OverBladeID ||
		got[0].AssistBladeID != bey.AssistBladeID {
		t.Fatalf("CX parts did not round-trip: %+v", got[0])
	}

	// WolfHunt F0-60DB — a plain CX: chip + main blade + assist, no Over Blade.
	t.Run("plain CX has no over blade", func(t *testing.T) {
		st, _, reg := seedCheckin(t)
		svc := newSvc(st)
		_, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
			ChipID:        partNamed(t, st, domain.PartTypeChip, "Wolf"),
			BladeID:       partNamed(t, st, domain.PartTypeMainBlade, "Hunt"),
			AssistBladeID: partNamed(t, st, domain.PartTypeAssistBlade, "Free"),
			RatchetID:     partNamed(t, st, domain.PartTypeRatchet, "0-60"),
			BitID:         partNamed(t, st, domain.PartTypeBit, "Disk Ball"),
		})
		if err != nil {
			t.Fatalf("WolfHunt F0-60DB rejected: %v", err)
		}
	})

	t.Run("over blade on a non-expand main blade", func(t *testing.T) {
		// The ids come from one seeded store; cx() seeds its own to submit into.
		st, _, _ := seedCheckin(t)
		in := BeyInput{
			ChipID:        partNamed(t, st, domain.PartTypeChip, "Bahamut"),
			BladeID:       partNamed(t, st, domain.PartTypeMainBlade, "Hunt"),
			OverBladeID:   partNamed(t, st, domain.PartTypeOverBlade, "Break"),
			AssistBladeID: partNamed(t, st, domain.PartTypeAssistBlade, "Knuckle"),
			RatchetID:     partNamed(t, st, domain.PartTypeRatchet, "0-60"),
			BitID:         partNamed(t, st, domain.PartTypeBit, "Ignition"),
		}
		if err := cx(t, in); !errors.Is(err, domain.ErrOverBladeNeedsExpand) {
			t.Fatalf("err = %v, want ErrOverBladeNeedsExpand", err)
		}
	})

	t.Run("CX blade without a chip or assist", func(t *testing.T) {
		st, _, reg := seedCheckin(t)
		svc := newSvc(st)
		_, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
			BladeID:   partNamed(t, st, domain.PartTypeMainBlade, "Hunt"),
			RatchetID: partNamed(t, st, domain.PartTypeRatchet, "0-60"),
			BitID:     partNamed(t, st, domain.PartTypeBit, "Ignition"),
		})
		if !errors.Is(err, domain.ErrBeyComposition) {
			t.Fatalf("err = %v, want ErrBeyComposition", err)
		}
	})

	t.Run("ratchet-integrated blade takes no ratchet", func(t *testing.T) {
		st, _, reg := seedCheckin(t)
		svc := newSvc(st)
		blade := partNamed(t, st, domain.PartTypeRatchetBlade, "GloryValkyrie")
		bit := partNamed(t, st, domain.PartTypeBit, "Low Flat")
		if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
			BladeID: blade, BitID: bit,
		}); err != nil {
			t.Fatalf("GloryValkyrie LF rejected without a ratchet: %v", err)
		}
		if err := cx(t, BeyInput{
			BladeID:   blade,
			RatchetID: partNamed(t, st, domain.PartTypeRatchet, "3-60"),
			BitID:     bit,
		}); !errors.Is(err, domain.ErrBeyComposition) {
			t.Fatalf("err = %v, want ErrBeyComposition", err)
		}
	})

	t.Run("clock mirage only takes Simple Type Ratchets", func(t *testing.T) {
		st, _, _ := seedCheckin(t)
		blade := partNamed(t, st, domain.PartTypeBlade, "ClockMirage")
		ratchet := func(n string) string { return partNamed(t, st, domain.PartTypeRatchet, n) }

		// The whole RBT set (Category:RBT-Ratchets) is accepted.
		for _, r := range []string{"9-65", "3-85", "4-55", "7-55", "M-85"} {
			if err := cx(t, BeyInput{
				BladeID: blade, RatchetID: ratchet(r), BitID: partNamed(t, st, domain.PartTypeBit, "Ball"),
			}); err != nil {
				t.Fatalf("ClockMirage with Simple Type Ratchet %s rejected: %v", r, err)
			}
		}
		// A standard (rotating-joint) ratchet is not.
		if err := cx(t, BeyInput{
			BladeID: blade, RatchetID: ratchet("9-60"), BitID: partNamed(t, st, domain.PartTypeBit, "Ball"),
		}); !errors.Is(err, domain.ErrRatchetRestricted) {
			t.Fatalf("err = %v, want ErrRatchetRestricted", err)
		}
		// Nor is a ratchet-integrated bit, which brings its own standard ratchet.
		if err := cx(t, BeyInput{
			BladeID: blade, BitID: partNamed(t, st, domain.PartTypeRatchetBit, "Turbo"),
		}); !errors.Is(err, domain.ErrRatchetRestricted) {
			t.Fatalf("err = %v, want ErrRatchetRestricted", err)
		}
	})

	t.Run("a ratchet-integrated bit fills both slots by itself", func(t *testing.T) {
		st, _, reg := seedCheckin(t)
		svc := newSvc(st)
		turbo := partNamed(t, st, domain.PartTypeRatchetBit, "Turbo")
		// PegasusBlast ATr: Pegasus + Blast + Assault + Turbo.
		if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
			ChipID:        partNamed(t, st, domain.PartTypeChip, "Pegasus"),
			BladeID:       partNamed(t, st, domain.PartTypeMainBlade, "Blast"),
			AssistBladeID: partNamed(t, st, domain.PartTypeAssistBlade, "Assault"),
			BitID:         turbo,
		}); err != nil {
			t.Fatalf("PegasusBlast ATr rejected: %v", err)
		}
		got, err := svc.ListOwnBeys(ctx, "user-1", reg.ID)
		if err != nil || len(got) != 1 {
			t.Fatalf("stored beys = %d (err %v), want 1", len(got), err)
		}
		if got[0].RatchetID != "" {
			t.Errorf("ratchet_id = %q, want empty — Turbo brings its own", got[0].RatchetID)
		}
		// The form fills both fields with the same part; sending it in the
		// ratchet slot as well is the same part, so it is accepted.
		if err := cx(t, BeyInput{
			BladeID:   partNamed(t, st, domain.PartTypeBlade, "DranSword"),
			RatchetID: turbo, BitID: turbo,
		}); err != nil {
			t.Fatalf("DranSword with Turbo in both slots rejected: %v", err)
		}
		// A different ratchet alongside it is an extra part.
		if err := cx(t, BeyInput{
			BladeID:   partNamed(t, st, domain.PartTypeBlade, "DranSword"),
			RatchetID: partNamed(t, st, domain.PartTypeRatchet, "3-60"),
			BitID:     turbo,
		}); !errors.Is(err, domain.ErrBeyComposition) {
			t.Fatalf("err = %v, want ErrBeyComposition", err)
		}
	})

	t.Run("a plain blade may not carry CX parts", func(t *testing.T) {
		st, _, reg := seedCheckin(t)
		svc := newSvc(st)
		_, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
			BladeID:       partNamed(t, st, domain.PartTypeBlade, "DranSword"),
			ChipID:        partNamed(t, st, domain.PartTypeChip, "Dran"),
			AssistBladeID: partNamed(t, st, domain.PartTypeAssistBlade, "Free"),
			RatchetID:     partNamed(t, st, domain.PartTypeRatchet, "3-60"),
			BitID:         partNamed(t, st, domain.PartTypeBit, "Flat"),
		})
		if !errors.Is(err, domain.ErrBeyComposition) {
			t.Fatalf("err = %v, want ErrBeyComposition", err)
		}
	})
}

// A 3on3 deck is "three Beyblades with different parts": no part may appear in
// two beys of the same deck (D51).
func TestDeckPartsMustBeUnique(t *testing.T) {
	ctx := context.Background()
	st, _, _ := seedCheckin(t)
	now := time.Now().UTC()
	ev, err := st.CreateEvent(ctx, domain.Event{
		ID: "event-3g", SeasonID: "season-1", Name: "3G Cup", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen, PriceIDR: 50000, DeckSize: 3,
	})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	reg, err := st.CreateRegistration(ctx, domain.Registration{
		ID: "reg-3g", EventID: ev.ID, UserID: "user-1",
		Status: domain.RegStatusRegistered, ProofCode: "CODE3G",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	svc := newSvc(st)

	part := func(typ domain.PartType, name string) string { return partNamed(t, st, typ, name) }
	first := BeyInput{
		BladeID:   part(domain.PartTypeBlade, "DranSword"),
		RatchetID: part(domain.PartTypeRatchet, "3-60"),
		BitID:     part(domain.PartTypeBit, "Flat"),
	}
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, first); err != nil {
		t.Fatalf("first bey: %v", err)
	}

	// Reusing the blade — while every other part is new — is refused, and the
	// message names the part.
	err = submit3g(t, svc, reg.ID, BeyInput{
		BladeID:   first.BladeID,
		RatchetID: part(domain.PartTypeRatchet, "4-60"),
		BitID:     part(domain.PartTypeBit, "Ball"),
	})
	if !errors.Is(err, domain.ErrPartRepeated) {
		t.Fatalf("err = %v, want ErrPartRepeated", err)
	}
	if !strings.Contains(err.Error(), "DranSword") {
		t.Errorf("error should name the repeated part, got %q", err.Error())
	}

	// A fully distinct bey is accepted (and the deck is not full).
	if _, err := svc.SubmitBey(ctx, "user-1", reg.ID, BeyInput{
		BladeID:   part(domain.PartTypeBlade, "WizardArrow"),
		RatchetID: part(domain.PartTypeRatchet, "4-60"),
		BitID:     part(domain.PartTypeBit, "Ball"),
	}); err != nil {
		t.Fatalf("distinct bey rejected: %v", err)
	}

	// A ratchet-integrated bit is one part: putting Turbo in both slots of one
	// bey is fine, but Turbo in a second bey is a repeat. A user registers once
	// per event, so this deck lives on its own event.
	ev2, err := st.CreateEvent(ctx, domain.Event{
		ID: "event-3g-2", SeasonID: "season-1", Name: "3G Cup 2", Date: now.Add(24 * time.Hour),
		Status: domain.EventStatusOpen, PriceIDR: 50000, DeckSize: 3,
	})
	if err != nil {
		t.Fatalf("event 2: %v", err)
	}
	reg2, err := st.CreateRegistration(ctx, domain.Registration{
		ID: "reg-3g-2", EventID: ev2.ID, UserID: "user-1",
		Status: domain.RegStatusRegistered, ProofCode: "CODE3G2",
	})
	if err != nil {
		t.Fatalf("register 2: %v", err)
	}
	turbo := part(domain.PartTypeRatchetBit, "Turbo")
	if _, err := svc.SubmitBey(ctx, "user-1", reg2.ID, BeyInput{
		BladeID: part(domain.PartTypeBlade, "DranSword"), RatchetID: turbo, BitID: turbo,
	}); err != nil {
		t.Fatalf("ratchet-bit in both slots rejected: %v", err)
	}
	if err := submit3g(t, svc, reg2.ID, BeyInput{
		BladeID: part(domain.PartTypeBlade, "WizardArrow"), BitID: turbo,
	}); !errors.Is(err, domain.ErrPartRepeated) {
		t.Fatalf("reused ratchet-bit: err = %v, want ErrPartRepeated", err)
	}
}

// submit3g adds a bey to a 3G registration without failing the test.
func submit3g(t *testing.T, svc *Service, regID string, in BeyInput) error {
	t.Helper()
	_, err := svc.SubmitBey(context.Background(), "user-1", regID, in)
	return err
}
