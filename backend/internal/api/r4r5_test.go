package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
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

// R5.2 (HTTP): confirming a registration with no bey -> 422, unchanged; with
// beys but no deck photo -> 422 ErrDeckPhotoRequired (D18).
func TestAC_R5_2_ConfirmEmptyRegistrationHTTP(t *testing.T) {
	h, st, admin, player, _, regID := setupFlow(t, false)

	// No beys at all.
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("confirm empty: got %d, want 422; body=%v", rec.Code, body)
	}

	// Bey declared but no deck photo yet → deck photo required.
	b, r, bit := apiParts(t, st)
	rec, _ = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b, r, bit)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit bey: got %d", rec.Code)
	}
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body["error"].(string), "deck") {
		t.Fatalf("confirm no photo: got %d body=%v, want 422 mentioning the deck", rec.Code, body)
	}
}

// D17 + D18 (HTTP): a 3G event requires exactly 3 beys AND the single deck
// photo — an incomplete deck cannot be confirmed (AC-R5.6), a 4th bey is
// refused (AC-R4.3), and confirm stays blocked until the photo is uploaded.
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

	// Two beys then confirm → 422 count mismatch (mentions the 3G format). Each
	// bey uses different parts (D51).
	for i := 0; i < 2; i++ {
		b, r, bit := apiPartsN(t, st, i)
		rec, _ = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b, r, bit)
		if rec.Code != http.StatusCreated {
			t.Fatalf("submit bey %d: got %d", i+1, rec.Code)
		}
	}
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("confirm 2/3: got %d, want 422; body=%v", rec.Code, body)
	}
	if msg := body["error"]; !strings.Contains(msg.(string), "3G") {
		t.Fatalf("mismatch message = %v, want it to mention 3G", msg)
	}

	// Third bey fills the deck; a 4th is refused (AC-R4.3).
	b3, r3, bit3 := apiPartsN(t, st, 2)
	rec, _ = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b3, r3, bit3)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit bey 3: got %d", rec.Code)
	}
	b4, r4, bit4 := apiPartsN(t, st, 3)
	rec, body = doBeyJSON(t, h, "/api/registrations/"+regID+"/beys", player, b4, r4, bit4)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("4th bey: got %d, want 422; body=%v", rec.Code, body)
	}

	// A full parts deck with no photo cannot confirm yet (D18)…
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body["error"].(string), "deck") {
		t.Fatalf("confirm no photo: got %d body=%v, want 422 mentioning the deck", rec.Code, body)
	}

	// …upload the single deck photo, then confirm succeeds.
	rec, _ = doDeckPhotoUpload(t, h, "/api/registrations/"+regID+"/deck-photo", player, pngBytes())
	if rec.Code != http.StatusOK {
		t.Fatalf("deck photo upload: got %d", rec.Code)
	}
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm full deck: got %d; body=%v", rec.Code, body)
	}
}
