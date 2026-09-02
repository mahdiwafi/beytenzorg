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

func apiParts(t *testing.T, st *store.MemoryStore) (blade, ratchet, bit string) {
	t.Helper()
	parts, err := st.ListParts(context.Background())
	if err != nil {
		t.Fatalf("list parts: %v", err)
	}
	for _, p := range parts {
		switch {
		case p.Type == domain.PartTypeBlade && blade == "":
			blade = p.ID
		case p.Type == domain.PartTypeRatchet && ratchet == "":
			ratchet = p.ID
		case p.Type == domain.PartTypeBit && bit == "":
			bit = p.ID
		}
	}
	if blade == "" || ratchet == "" || bit == "" {
		t.Fatal("catalog is missing a blade/ratchet/bit")
	}
	return
}

func pngBytes() []byte {
	return []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x0, 0x1, 0x2, 0x3}
}

// doBeyUpload posts a multipart bey submission and parses the JSON response.
func doBeyUpload(t *testing.T, h http.Handler, method, path, token string,
	blade, ratchet, bit string, photo []byte) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("blade_id", blade)
	_ = mw.WriteField("ratchet_id", ratchet)
	_ = mw.WriteField("bit_id", bit)
	fw, _ := mw.CreateFormFile("photo", "bey.png")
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

func getPhoto(t *testing.T, h http.Handler, path, token string) *httptest.ResponseRecorder {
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
// player's registration, optionally with a submitted bey.
func setupFlow(t *testing.T, submitBey bool) (http.Handler, *store.MemoryStore, string, string, string, string) {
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

	if submitBey {
		b, r, bit := apiParts(t, st)
		rec, body := doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, b, r, bit, pngBytes())
		if rec.Code != http.StatusCreated {
			t.Fatalf("submit bey: got %d; body=%v", rec.Code, body)
		}
	}
	return h, st, admin, player, evID, regID
}

// AC-R4.1 + R4.2 (HTTP): participant photo upload moves the registration to
// submitted; bad parts or non-image uploads return 422 and leave it registered.
func TestAC_R4_UploadValidationHTTP(t *testing.T) {
	h, st, _, player, _, regID := setupFlow(t, false)
	b, r, bit := apiParts(t, st)

	rec, single := doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if rec.Code != http.StatusOK || single["registration"].(map[string]any)["status"] != string(domain.RegStatusRegistered) {
		t.Fatalf("expected registered before upload: %v", single)
	}

	// Bad part id -> 422, status unchanged (AC-R4.2).
	rec, body := doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, "nope", r, bit, pngBytes())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad part: got %d, want 422; body=%v", rec.Code, body)
	}
	// Non-image -> 422 (AC-R4.2).
	rec, _ = doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, b, r, bit, []byte("hello world, definitely not a png"))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad image: got %d, want 422", rec.Code)
	}

	// Valid upload -> submitted (AC-R4.1) + stored.
	rec, body = doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, b, r, bit, pngBytes())
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid upload: got %d; body=%v", rec.Code, body)
	}
	rec, single = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", player)
	if single["registration"].(map[string]any)["status"] != string(domain.RegStatusSubmitted) {
		t.Fatalf("status = %v, want submitted", single["registration"].(map[string]any)["status"])
	}
	rec, beys := doJSON(t, h, http.MethodGet, "/api/registrations/"+regID+"/beys", "", player)
	if rec.Code != http.StatusOK || len(beys["beys"].([]any)) != 1 {
		t.Fatalf("list beys: code=%d beys=%v", rec.Code, beys)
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
	beys := detail["registration"].(map[string]any)["beys"].([]any)
	if len(beys) != 1 || beys[0].(map[string]any)["blade_name"] == "" {
		t.Fatalf("detail beys wrong: %v", beys)
	}

	// The photo is served to the admin, hidden (404) from other participants.
	beyID := beys[0].(map[string]any)["id"].(string)
	photoRec := getPhoto(t, h, "/api/beys/"+beyID+"/photo", admin)
	if photoRec.Code != http.StatusOK || photoRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("admin photo: %d ct=%q", photoRec.Code, photoRec.Header().Get("Content-Type"))
	}
	other := registerToken(t, h, "other@example.com", "blader_two")
	if photoRec = getPhoto(t, h, "/api/beys/"+beyID+"/photo", other); photoRec.Code != http.StatusNotFound {
		t.Fatalf("other player photo: got %d, want 404", photoRec.Code)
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

// R5.2 (HTTP): confirming a registration with no photo -> 422, unchanged.
func TestAC_R5_2_ConfirmEmptyRegistrationHTTP(t *testing.T) {
	h, _, admin, _, _, regID := setupFlow(t, false)
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("confirm empty: got %d, want 422; body=%v", rec.Code, body)
	}
}

// D17 (HTTP): a 3G event requires exactly 3 beys — an incomplete deck cannot be
// confirmed (AC-R5.6) and a 4th upload is refused (AC-R4.3).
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
	b, r, bit := apiParts(t, st)

	// Two beys then confirm → 422 count mismatch.
	for i := 0; i < 2; i++ {
		rec, _ = doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, b, r, bit, pngBytes())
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

	// Third bey makes the deck full; confirm succeeds.
	rec, _ = doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, b, r, bit, pngBytes())
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit bey 3: got %d", rec.Code)
	}
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm full deck: got %d; body=%v", rec.Code, body)
	}

	// A 4th upload is refused once the deck is full (AC-R4.3).
	rec, body = doBeyUpload(t, h, http.MethodPost, "/api/registrations/"+regID+"/beys", player, b, r, bit, pngBytes())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("4th bey: got %d, want 422; body=%v", rec.Code, body)
	}
}
