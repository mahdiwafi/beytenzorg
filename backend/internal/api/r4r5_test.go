package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/catalog"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

func seedAPICatalog(t *testing.T, st *store.MemoryStore) {
	t.Helper()
	if err := catalog.Seed(context.Background(), st); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
}

// apiPartsN returns the i-th blade/ratchet/bit, so a multi-bey deck can be
// built from distinct parts (D51: no part repeats within a deck).
func apiPartsN(t *testing.T, st *store.MemoryStore, i int) (blade, ratchet, bit string) {
	t.Helper()
	parts, err := st.ListParts(context.Background())
	if err != nil {
		t.Fatalf("list parts: %v", err)
	}
	pick := func(typ domain.PartType) string {
		var got []string
		for _, p := range parts {
			if p.Type == typ && p.Enabled {
				got = append(got, p.ID)
			}
		}
		if len(got) == 0 {
			t.Fatalf("catalog is missing a %s", typ)
		}
		return got[i%len(got)]
	}
	return pick(domain.PartTypeBlade), pick(domain.PartTypeRatchet), pick(domain.PartTypeBit)
}

func apiParts(t *testing.T, st *store.MemoryStore) (blade, ratchet, bit string) {
	return apiPartsN(t, st, 0)
}

func pngBytes() []byte {
	return []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x0, 0x1, 0x2, 0x3}
}

// doBeyJSON posts a JSON bey declaration (parts only — D18) and parses the
// JSON response.
func doBeyJSON(t *testing.T, h http.Handler, path, token, blade, ratchet, bit string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	body := `{"blade_id":"` + blade + `","ratchet_id":"` + ratchet + `","bit_id":"` + bit + `"}`
	return doJSON(t, h, http.MethodPost, path, body, token)
}

// doDeckPhotoUpload posts a multipart deck photo and parses the JSON response.
func doDeckPhotoUpload(t *testing.T, h http.Handler, path, token string, photo []byte) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return doPhotoUpload(t, h, http.MethodPost, path, token, photo)
}

// doPhotoUpload sends one multipart `photo` field to any method/path that takes
// one — a deck photo (R4) or an avatar (R11.3) — and parses the JSON response.
func doPhotoUpload(t *testing.T, h http.Handler, method, path, token string, photo []byte) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("photo", "deck.png")
	_, _ = fw.Write(photo)
	_ = mw.Close()

	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var parsed map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	}
	return rec, parsed
}

func getBytes(t *testing.T, h http.Handler, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// setupFlow seeds the catalog, an admin + player, an open event and the
// player's registration. When ready=true the player has also declared one bey
// and uploaded the deck photo (a fully submittable 1G deck).
func setupFlow(t *testing.T, ready bool) (http.Handler, *store.MemoryStore, string, string, string, string) {
	t.Helper()
	h, st := newApp(t)
	seedAPICatalog(t, st)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)
	evID := createEventFor(t, h, admin, seasonID)
	doJSON(t, h, http.MethodPatch, "/api/events/"+evID, `{"status":"open"}`, admin)

	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+evID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d; body=%v", rec.Code, regBody)
	}
	regID := regBody["registration"].(map[string]any)["id"].(string)

	if ready {
		b, r, bit := apiParts(t, st)
		rec, body := doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b, r, bit)
		if rec.Code != http.StatusCreated {
			t.Fatalf("submit bey: got %d; body=%v", rec.Code, body)
		}
		rec, body = doDeckPhotoUpload(t, h, "/api/registrations/"+regID+"/deck-photo", player, pngBytes())
		if rec.Code != http.StatusOK {
			t.Fatalf("upload deck photo: got %d; body=%v", rec.Code, body)
		}
	}
	return h, st, admin, player, evID, regID
}

// AC-R4.1 + R4.2 (HTTP): declaring a bey's parts moves the registration to
// submitted; bad parts or a non-image deck photo return 422 unchanged.
func TestAC_R4_UploadValidationHTTP(t *testing.T) {
	h, st, _, player, _, regID := setupFlow(t, false)
	b, r, bit := apiParts(t, st)

	rec, single := doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK || single["registration"].(map[string]any)["status"] != string(domain.RegStatusRegistered) {
		t.Fatalf("expected registered before upload: %v", single)
	}

	// Bad part id -> 422, status unchanged (AC-R4.2).
	rec, body := doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, "nope", r, bit)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad part: got %d, want 422; body=%v", rec.Code, body)
	}

	// Valid bey -> submitted (AC-R4.1).
	rec, body = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b, r, bit)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid bey: got %d; body=%v", rec.Code, body)
	}

	// Non-image deck photo -> 422 (AC-R4.2).
	rec, _ = doDeckPhotoUpload(t, h, "/api/registrations/"+regID+"/deck-photo", player, []byte("hello world, definitely not a png"))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad deck image: got %d, want 422", rec.Code)
	}

	// Valid deck photo -> 200 + status stays submitted.
	rec, body = doDeckPhotoUpload(t, h, "/api/registrations/"+regID+"/deck-photo", player, pngBytes())
	if rec.Code != http.StatusOK {
		t.Fatalf("valid deck photo: got %d; body=%v", rec.Code, body)
	}
	rec, single = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if single["registration"].(map[string]any)["status"] != string(domain.RegStatusSubmitted) {
		t.Fatalf("status = %v, want submitted", single["registration"].(map[string]any)["status"])
	}
	rec, beys := doJSON(t, h, http.MethodGet, "/api/registrations/"+regID+"/beys", "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("list beys: code=%d", rec.Code)
	}
	beysMap := beys["beys"].([]any)
	if len(beysMap) != 1 || beys["has_deck_photo"] != true {
		t.Fatalf("list beys wrong: %v", beys)
	}
	if beys["deck_photo_url"] != "/api/registrations/"+regID+"/deck-photo" {
		t.Fatalf("deck_photo_url = %v", beys["deck_photo_url"])
	}
}

// AC-R5.1/5.4/5.5 over HTTP: queue + detail show the submission, a player
// cannot confirm, and confirming reveals the proof code.
func TestAC_R5_AdminConfirmFlowHTTP(t *testing.T) {
	h, _, admin, player, evID, regID := setupFlow(t, true)

	// R5.1 — admin queue + detail show the submission on the admin's device.
	rec, queue := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("queue: got %d", rec.Code)
	}
	regs := queue["registrations"].([]any)
	if len(regs) != 1 {
		t.Fatalf("queue has %d rows, want 1", len(regs))
	}
	row := regs[0].(map[string]any)
	if row["username"] != "blader_one" || row["has_photo"] != true || row["bey_count"] != float64(1) {
		t.Fatalf("queue row wrong: %v", row)
	}

	rec, detail := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+regID, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: got %d", rec.Code)
	}
	d := detail["registration"].(map[string]any)
	beys := d["beys"].([]any)
	if len(beys) != 1 || beys[0].(map[string]any)["blade_name"] == "" {
		t.Fatalf("detail beys wrong: %v", beys)
	}
	if d["has_deck_photo"] != true || d["deck_photo_url"] != "/api/registrations/"+regID+"/deck-photo" {
		t.Fatalf("detail deck photo flags wrong: %v", d)
	}

	// The deck photo is served to the admin, hidden (404) from other players.
	photoRec := getBytes(t, h, "/api/registrations/"+regID+"/deck-photo", admin)
	if photoRec.Code != http.StatusOK || photoRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("admin deck photo: %d ct=%q", photoRec.Code, photoRec.Header().Get("Content-Type"))
	}
	other := registerToken(t, h, "other@example.com", "blader_two")
	if photoRec = getBytes(t, h, "/api/registrations/"+regID+"/deck-photo", other); photoRec.Code != http.StatusNotFound {
		t.Fatalf("other player deck photo: got %d, want 404", photoRec.Code)
	}

	// R5.5 — a non-admin cannot confirm.
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", player)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("player confirm: got %d, want 403; body=%v", rec.Code, body)
	}

	// R5.1 — confirm flips status and reveals the proof code to the player.
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm: got %d; body=%v", rec.Code, body)
	}
	rec, single := doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("single: got %d", rec.Code)
	}
	singleReg := single["registration"].(map[string]any)
	if singleReg["status"] != string(domain.RegStatusConfirmed) {
		t.Fatalf("status = %v, want confirmed", singleReg["status"])
	}
	if code, present := singleReg["proof_code"].(string); !present || code == "" {
		t.Fatal("expected proof_code once confirmed (AC-R5.1)")
	}
}

// R5.3 (HTTP): admin request retake attaches the note and keeps `submitted`.
func TestAC_R5_3_RetakeHTTP(t *testing.T) {
	h, _, admin, _, _, regID := setupFlow(t, true)
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/retake",
		`{"note":"photo is too dark"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("retake: got %d; body=%v", rec.Code, body)
	}
	rec, detail := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+regID, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: %d", rec.Code)
	}
	d := detail["registration"].(map[string]any)
	if d["status"] != string(domain.RegStatusSubmitted) || d["admin_note"] != "photo is too dark" {
		t.Fatalf("after retake: status=%v note=%v", d["status"], d["admin_note"])
	}
}

// AC-R5.2 (HTTP, D58): the desk verifies a registration that declared nothing
// at all — no beys, no photo — and non-admins cannot reach the button.
func TestAC_R5_2_ConfirmEmptyRegistrationHTTP(t *testing.T) {
	h, _, admin, player, _, regID := setupFlow(t, false)

	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("player confirm: got %d, want 403", rec.Code)
	}
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm with no deck at all: got %d, want 200; body=%v", rec.Code, body)
	}
	d := body["registration"].(map[string]any)
	if d["status"] != string(domain.RegStatusConfirmed) || d["confirmed_at"] == nil {
		t.Fatalf("after confirm: status=%v confirmed_at=%v", d["status"], d["confirmed_at"])
	}
	if beys, _ := d["beys"].([]any); len(beys) != 0 {
		t.Fatalf("beys = %v, want none declared", beys)
	}
}

// AC-R5.6 / D55 (HTTP): the desk press carries a mark. Both marks mean verified
// and both need no deck (D58); only Verified settles the fee, while arriving
// late stays unpaid until the player reaches the desk (D102). "arriving_late"
// is the lesser mark, the
// queue can be filtered to it (and lists it first when it is not), and a later
// "verified" press upgrades it — the same mark is a no-op and nothing ever
// downgrades (mark-only upgrades, AC-R5.6).
func TestAC_R5_6_DeskMarksHTTP(t *testing.T) {
	h, _, admin, player, evID, regID := setupFlow(t, true)
	late, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm",
		`{"mark":"arriving_late"}`, admin)
	if late.Code != http.StatusOK {
		t.Fatalf("late confirm: got %d; body=%v", late.Code, body)
	}
	if body["mark"] != string(domain.MarkArrivingLate) {
		t.Fatalf("mark = %v, want arriving_late", body["mark"])
	}
	d := body["registration"].(map[string]any)
	if d["status"] != string(domain.RegStatusConfirmed) || d["arriving_late"] != true {
		t.Fatalf("late reg = %v", d)
	}
	// D102 — a late player is in the bracket but the fee is still due.
	if d["paid"] != false {
		t.Fatalf("late reg paid = %v, want false", d["paid"])
	}

	// A bad mark is refused before anything is written.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm",
		`{"mark":"maybe"}`, admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mark: got %d, want 400", rec.Code)
	}

	// A second player verified at the table, plus the mark on their own view:
	// every QR carries the name it stands for (D62).
	other := registerToken(t, h, "other@example.com", "blader_two")
	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+evID+"/register", "", other)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second register: got %d; body=%v", rec.Code, regBody)
	}
	reg2 := regBody["registration"].(map[string]any)["id"].(string)
	if rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+reg2+"/confirm", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("confirm at table: got %d; body=%v", rec.Code, body)
	}

	rec, mine := doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK || mine["registration"].(map[string]any)["username"] != "blader_one" {
		t.Fatalf("own registration should carry the username the QR stands for: %v", mine)
	}

	// R5.6 — the queue lists the late players first, and filters to exactly them.
	rec, queue := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("queue: got %d", rec.Code)
	}
	rows := queue["registrations"].([]any)
	if len(rows) != 2 {
		t.Fatalf("queue has %d rows, want 2", len(rows))
	}
	first := rows[0].(map[string]any)
	if first["username"] != "blader_one" || first["arriving_late"] != true || first["mark"] != string(domain.MarkArrivingLate) {
		t.Fatalf("late player should lead the queue: %v", first)
	}
	if last := rows[1].(map[string]any); last["username"] != "blader_two" || last["arriving_late"] != false {
		t.Fatalf("verified player should follow: %v", last)
	}

	rec, chase := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?filter=late", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("chase list: got %d", rec.Code)
	}
	if got := chase["registrations"].([]any); len(got) != 1 || got[0].(map[string]any)["username"] != "blader_one" {
		t.Fatalf("chase list = %v, want only blader_one", got)
	}
	// D103 — the other working sets: both players were pressed at the desk, so
	// the accepted list holds both and nobody is still pending.
	rec, accepted := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?filter=accepted", "", admin)
	if rec.Code != http.StatusOK || len(accepted["registrations"].([]any)) != 2 {
		t.Fatalf("accepted list: got %d; body=%v", rec.Code, accepted)
	}
	rec, pending := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?filter=pending", "", admin)
	if rec.Code != http.StatusOK || len(pending["registrations"].([]any)) != 0 {
		t.Fatalf("pending list: got %d; body=%v", rec.Code, pending)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?filter=who", "", admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad queue filter: got %d, want 400", rec.Code)
	}

	// D105 — the queue searches by username or proof code, case-insensitively,
	// and combines with an active filter.
	rec, byName := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?q=BLADER_TWO", "", admin)
	if rec.Code != http.StatusOK || len(byName["registrations"].([]any)) != 1 ||
		byName["registrations"].([]any)[0].(map[string]any)["username"] != "blader_two" {
		t.Fatalf("username search: got %d; body=%v", rec.Code, byName)
	}
	rec, detail2 := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+reg2, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("registration detail: got %d; body=%v", rec.Code, detail2)
	}
	proof2, _ := detail2["registration"].(map[string]any)["proof_code"].(string)
	rec, byCode := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?q="+proof2, "", admin)
	if rec.Code != http.StatusOK || proof2 == "" || len(byCode["registrations"].([]any)) != 1 {
		t.Fatalf("proof-code search: got %d; body=%v", rec.Code, byCode)
	}
	rec, scoped := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?filter=pending&q=blader_two", "", admin)
	if rec.Code != http.StatusOK || len(scoped["registrations"].([]any)) != 0 {
		t.Fatalf("search inside pending: got %d; body=%v", rec.Code, scoped)
	}
	if rec, empty := doJSON(t, h, http.MethodGet, "/api/admin/events/"+evID+"/registrations?q=nobody-here", "", admin); rec.Code != http.StatusOK || len(empty["registrations"].([]any)) != 0 {
		t.Fatalf("no-match search: got %d; body=%v", rec.Code, empty)
	}

	// The mark only ever upgrades: a "verified" press lifts them to the table,
	// and a later "arriving_late" press cannot push them back down.
	if _, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", `{"mark":"verified"}`, admin); body["mark"] != string(domain.MarkVerified) {
		t.Fatalf("upgrade mark = %v, want verified", body["mark"])
	}
	if _, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", `{"mark":"arriving_late"}`, admin); body["mark"] != string(domain.MarkVerified) {
		t.Fatalf("press should not downgrade the mark: %v", body["mark"])
	}
	rec, detail := doJSON(t, h, http.MethodGet, "/api/admin/registrations/"+regID, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: got %d", rec.Code)
	}
	if dd := detail["registration"].(map[string]any); dd["mark"] != string(domain.MarkVerified) || dd["arriving_late"] != false {
		t.Fatalf("detail mark = %v / arriving_late = %v", dd["mark"], dd["arriving_late"])
	} else if dd["paid"] != true {
		t.Fatalf("detail paid = %v, want true after the Verified press", dd["paid"])
	}
}

// D17 + D18/D58 (HTTP): a 3G event caps the deck at three beys — a 4th is
// refused (AC-R4.3) — and the single deck photo uploads, while the desk
// verification itself waits on neither.
func TestDeckSize3G_HTTP_Flow(t *testing.T) {
	h, st := newApp(t)
	seedAPICatalog(t, st)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	date := ts(time.Now().Add(48 * time.Hour))
	rec, evBody := doJSON(t, h, http.MethodPost, "/api/events", `{
		"season_id":"`+seasonID+`","name":"3G Cup","date":"`+date+`",
		"location":"Bandung","price_idr":50000,"deck_size":3,
		"status":"open","is_rated":true
	}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create 3G event: got %d; body=%v", rec.Code, evBody)
	}
	if evBody["deck_size"] != float64(3) {
		t.Fatalf("deck_size = %v, want 3", evBody["deck_size"])
	}
	evID := evBody["id"].(string)

	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+evID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d", rec.Code)
	}
	regID := regBody["registration"].(map[string]any)["id"].(string)

	// Three beys fill a 3G deck; each uses different parts (D51).
	for i := 0; i < 3; i++ {
		b, r, bit := apiPartsN(t, st, i)
		rec, _ = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b, r, bit)
		if rec.Code != http.StatusCreated {
			t.Fatalf("submit bey %d: got %d", i+1, rec.Code)
		}
	}
	// A 4th bey is refused: the event's format caps the deck (AC-R4.3).
	b4, r4, bit4 := apiPartsN(t, st, 3)
	rec, body := doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b4, r4, bit4)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("4th bey: got %d, want 422; body=%v", rec.Code, body)
	}

	// The single deck photo still uploads (D18)…
	rec, _ = doDeckPhotoUpload(t, h, "/api/registrations/"+regID+"/deck-photo", player, pngBytes())
	if rec.Code != http.StatusOK {
		t.Fatalf("deck photo upload: got %d", rec.Code)
	}
	// …and the desk verifies the player (D58).
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm full deck: got %d; body=%v", rec.Code, body)
	}
}
