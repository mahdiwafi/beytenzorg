// tmp_liveverify: end-to-end live check of the D18 deck-photo flow against the
// deployed API (BASE) using a throwaway admin (promoted via DATABASE_URL).
// Every row it creates is deleted at the end. Run from backend/:
//   BASE=https://... DATABASE_URL=postgres://... go run ./tmp_liveverify
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var base = strings.TrimRight(os.Getenv("BASE"), "/")

var dbURL = os.Getenv("DATABASE_URL")

func main() {
	if base == "" || dbURL == "" {
		fatal("set BASE and DATABASE_URL")
	}
	ctx := context.Background()
	suffix := fmt.Sprint(time.Now().UnixNano() % 1_000_000_000)
	adminEmail := "lvadmin" + suffix + "@example.com"
	playerEmail := "lvplayer" + suffix + "@example.com"
	otherEmail := "lvother" + suffix + "@example.com"
	adminUser := "lvad" + suffix[:9]
	playerUser := "lvpl" + suffix[:9]
	otherUser := "lvot" + suffix[:9]
	pass := "LiveCheckPass123!"

	ok := func(cond bool, label string, extra ...any) {
		if !cond {
			fatal("%s FAILED %v", label, extra)
		}
		fmt.Println("PASS", label)
	}

	// 1) register admin (409 → already exists → login), promote via DB.
	adminTok := register(ctx, adminEmail, pass, adminUser)
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		fatal("db connect: %v", err)
	}
	defer pool.Close()
	tag, err := pool.Exec(ctx, `UPDATE users SET role='admin' WHERE email=$1`, adminEmail)
	if err != nil {
		fatal("promote: %v", err)
	}
	ok(tag.RowsAffected() == 1, "promote throwaway admin")
	// The old token still claims participant — log in again for an admin session.
	adminTok = login(ctx, adminEmail, pass)

	playerTok := register(ctx, playerEmail, pass, playerUser)
	otherTok := register(ctx, otherEmail, pass, otherUser)

	// 2) admin: season + 3G open event.
	sn := createSeason(ctx, adminTok)
	ev := createEvent(ctx, adminTok, sn, suffix)
	ok(ev["deck_size"] == float64(3), "event deck_size 3G")

	// 3) player registers.
	regBody := doJSON(ctx, http.MethodPost, "/api/events/"+str(ev["id"])+"/register", playerTok, "")
	ok(regBody.code == 201, "player registers", regBody.body)
	regID := str(regBody.body["registration"].(map[string]any)["id"])

	// 4) initial queue shows 0 beys, no photo.
	q := doJSON(ctx, http.MethodGet, "/api/admin/events/"+str(ev["id"])+"/registrations", adminTok, "")
	ok(q.code == 200, "queue fetch")
	rows := q.body["registrations"].([]any)
	ok(len(rows) == 1, "queue has 1 registration", rows)
	row := rows[0].(map[string]any)
	ok(row["bey_count"] == float64(0) && row["has_photo"] == false, "queue row empty")

	b, r, bit := parts(ctx)

	// 5) two beys → confirm 422 "3G".
	for i := 0; i < 2; i++ {
		post := doJSON(ctx, http.MethodPost, "/api/registrations/"+regID+"/beys", playerTok,
			`{"blade_id":"`+b+`","ratchet_id":"`+r+`","bit_id":"`+bit+`"}`)
		ok(post.code == 201, fmt.Sprintf("bey %d submitted", i+1), post.body)
	}
	c := doJSON(ctx, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", adminTok, "")
	ok(c.code == 422 && strings.Contains(str(c.body["error"]), "3G"), "confirm 2/3 → 422 mentions 3G", c.body)

	// 6) deck photo upload (multipart) — required before confirm (D18).
	photo := doPhoto(ctx, "/api/registrations/"+regID+"/deck-photo", playerTok)
	ok(photo.code == 200 && photo.body["has_deck_photo"] == true, "deck photo uploaded", photo.body)

	// 7) still 2 beys → confirm 422 (count mismatch); beys full but photo now present.
	c = doJSON(ctx, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", adminTok, "")
	ok(c.code == 422, "confirm with photo but 2/3 still 422", c.body)

	// 8) third bey → deck full; fourth refused.
	post := doJSON(ctx, http.MethodPost, "/api/registrations/"+regID+"/beys", playerTok,
		`{"blade_id":"`+b+`","ratchet_id":"`+r+`","bit_id":"`+bit+`"}`)
	ok(post.code == 201, "bey 3 submitted", post.body)
	post = doJSON(ctx, http.MethodPost, "/api/registrations/"+regID+"/beys", playerTok,
		`{"blade_id":"`+b+`","ratchet_id":"`+r+`","bit_id":"`+bit+`"}`)
	ok(post.code == 422, "4th bey → 422 deck full", post.body)

	// 9) full deck + photo → confirm 200.
	c = doJSON(ctx, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", adminTok, "")
	ok(c.code == 200, "confirm full deck + photo", c.body)

	// 10) player sees confirmed + proof code.
	me := doJSON(ctx, http.MethodGet, "/api/me/registrations", playerTok, "")
	ok(me.code == 200, "my registrations")
	found := false
	for _, x := range me.body["registrations"].([]any) {
		r0 := x.(map[string]any)
		if str(r0["id"]) == regID && str(r0["status"]) == "confirmed" {
			pc, has := r0["proof_code"].(string)
			found = has && pc != ""
			break
		}
	}
	ok(found, "proof code revealed after confirm")

	// 11) admin detail + deck-photo bytes.
	d := doJSON(ctx, http.MethodGet, "/api/admin/registrations/"+regID, adminTok, "")
	det := d.body["registration"].(map[string]any)
	ok(d.code == 200 && det["has_deck_photo"] == true && len(det["beys"].([]any)) == 3, "admin detail deck", det)
	ph := getRaw(ctx, "/api/registrations/"+regID+"/deck-photo", adminTok)
	ok(ph.code == 200 && strings.HasPrefix(ph.ct, "image/"), "admin fetches deck photo", ph.ct)
	ph = getRaw(ctx, "/api/registrations/"+regID+"/deck-photo", otherTok)
	ok(ph.code == 404, "non-owner deck photo hidden")

	// cleanup
	cleanup(ctx, pool, str(ev["id"]), sn, []string{adminEmail, playerEmail, otherEmail})
	fmt.Println("ALL DECK-PHOTO LIVE CHECKS PASSED (rows cleaned)")
}

type apiResp struct {
	code int
	ct   string
	body map[string]any
}

func login(ctx context.Context, email, pass string) string {
	body := fmt.Sprintf(`{"email":%q,"password":%q}`, email, pass)
	r := doJSON(ctx, http.MethodPost, "/api/auth/login", "", body)
	if r.code != 200 {
		fatal("login: %d %v", r.code, r.body)
	}
	return str(r.body["token"])
}

func register(ctx context.Context, email, pass, user string) string {
	body := fmt.Sprintf(`{"email":%q,"password":%q,"username":%q}`, email, pass, user)
	r := doJSON(ctx, http.MethodPost, "/api/auth/register", "", body)
	if r.code == 409 { // exists from an earlier run → login
		l := doJSON(ctx, http.MethodPost, "/api/auth/login", "", body)
		if l.code != 200 {
			fatal("login %s: %d %v", email, l.code, l.body)
		}
		return str(l.body["token"])
	}
	if r.code != 201 {
		fatal("register %s: %d %v", email, r.code, r.body)
	}
	return str(r.body["token"])
}

func createSeason(ctx context.Context, tok string) string {
	now := time.Now().UTC()
	body := fmt.Sprintf(`{"name":"LV Season %d","starts_at":%q,"ends_at":%q}`,
		now.Unix(), now.Add(-time.Hour).Format(time.RFC3339), now.Add(30*24*time.Hour).Format(time.RFC3339))
	r := doJSON(ctx, http.MethodPost, "/api/seasons", tok, body)
	if r.code != 201 {
		fatal("create season: %d %v", r.code, r.body)
	}
	return str(r.body["id"])
}

func createEvent(ctx context.Context, tok, seasonID, suffix string) map[string]any {
	date := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	body := fmt.Sprintf(`{"season_id":%q,"name":"LV Deck3 Cup %s","date":%q,"location":"Bandung","price_idr":50000,"deck_size":3,"status":"open","is_rated":true}`, seasonID, suffix, date)
	r := doJSON(ctx, http.MethodPost, "/api/events", tok, body)
	if r.code != 201 {
		fatal("create event: %d %v", r.code, r.body)
	}
	return r.body
}

func parts(ctx context.Context) (string, string, string) {
	r := doJSON(ctx, http.MethodGet, "/api/catalog", "", "")
	if r.code != 200 {
		fatal("catalog: %d", r.code)
	}
	var blade, ratchet, bit string
	for _, p := range r.body["parts"].([]any) {
		m := p.(map[string]any)
		switch m["type"] {
		case "blade":
			blade = str(m["id"])
		case "ratchet":
			ratchet = str(m["id"])
		case "bit":
			bit = str(m["id"])
		}
	}
	if blade == "" || ratchet == "" || bit == "" {
		fatal("catalog incomplete")
	}
	return blade, ratchet, bit
}

func doJSON(ctx context.Context, method, path, tok, body string) apiResp {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		fatal("new request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	return send(req)
}

func doPhoto(ctx context.Context, path, tok string) apiResp {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("photo", "deck.png")
	_, _ = fw.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 1, 2, 3})
	_ = mw.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, &buf)
	if err != nil {
		fatal("photo request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	return send(req)
}

type rawResp struct {
	code int
	ct   string
}

func getRaw(ctx context.Context, path, tok string) rawResp {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		fatal("raw request: %v", err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal("raw do: %v", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return rawResp{code: res.StatusCode, ct: res.Header.Get("Content-Type")}
}

func send(req *http.Request) apiResp {
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal("request: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := apiResp{code: res.StatusCode, ct: res.Header.Get("Content-Type")}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out.body)
	}
	return out
}

func cleanup(ctx context.Context, pool *pgxpool.Pool, evID, seasonID string, emails []string) {
	q := []string{
		`DELETE FROM registration_photos WHERE registration_id IN (SELECT id FROM registrations WHERE event_id=$1)`,
		`DELETE FROM beys WHERE registration_id IN (SELECT id FROM registrations WHERE event_id=$1)`,
		`DELETE FROM registrations WHERE event_id=$1`,
		`DELETE FROM events WHERE id=$1 OR season_id=$2`,
		`DELETE FROM seasons WHERE id=$2`,
	}
	for _, s := range q {
		if _, err := pool.Exec(ctx, s, evID, seasonID); err != nil {
			fmt.Println("cleanup warn:", err)
		}
	}
	for _, e := range emails {
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE email=$1`, e); err != nil {
			fmt.Println("cleanup warn:", err)
		}
	}
	fmt.Println("cleanup done")
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func fatal(format string, a ...any) {
	fmt.Printf("FATAL: "+format+"\n", a...)
	os.Exit(1)
}
