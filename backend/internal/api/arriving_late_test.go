package api

import (
	"net/http"
	"testing"
	"time"
)

// D99 — a participant marks themselves arriving late on the event day. The
// mark is theirs only, it shows in the desk queue, a second press is refused,
// and the button is closed on any other day.
func TestD99_SelfMarkArrivingLateHTTP(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	eventJSON := `{"season_id":"` + seasonID + `","name":"Late Cup","date":"` + ts(time.Now()) +
		`","location":"Bandung","price_idr":50000,"status":"open","is_rated":true,"challonge_url":null}`
	rec, evBody := doJSON(t, h, http.MethodPost, "/api/events", eventJSON, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, evBody)
	}
	eventID, _ := evBody["id"].(string)

	rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d; body=%v", rec.Code, regBody)
	}
	reg, _ := regBody["registration"].(map[string]any)
	regID, _ := reg["id"].(string)
	if reg["can_mark_late"] != true {
		t.Fatalf("can_mark_late = %v, want true on the event day", reg["can_mark_late"])
	}
	if reg["checkin_mark"] != "" {
		t.Fatalf("checkin_mark = %v, want empty before the mark", reg["checkin_mark"])
	}
	if reg["paid"] != false {
		t.Fatalf("paid = %v, want false before the desk", reg["paid"])
	}

	rec, body := doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/arriving-late", "", player)
	if rec.Code != http.StatusOK {
		t.Fatalf("mark late: got %d; body=%v", rec.Code, body)
	}
	marked, _ := body["registration"].(map[string]any)
	if marked["checkin_mark"] != "arriving_late" {
		t.Fatalf("checkin_mark = %v, want arriving_late", marked["checkin_mark"])
	}
	if marked["can_mark_late"] != false {
		t.Fatalf("can_mark_late = %v, want false after the mark", marked["can_mark_late"])
	}
	if marked["paid"] != false {
		t.Fatalf("paid = %v, want false — the self-mark never settles the fee", marked["paid"])
	}

	// The desk sees it in the queue without the player saying anything.
	rec, qBody := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("queue: got %d; body=%v", rec.Code, qBody)
	}
	rows, _ := qBody["registrations"].([]any)
	if len(rows) != 1 {
		t.Fatalf("queue = %v, want one registration", qBody["registrations"])
	}
	row, _ := rows[0].(map[string]any)
	if row["arriving_late"] != true {
		t.Fatalf("queue arriving_late = %v, want true", row["arriving_late"])
	}
	// D100 — the mark came from the player and the desk has not verified them,
	// so this is the "needs verify" row.
	if row["self_late"] != true {
		t.Fatalf("queue self_late = %v, want true", row["self_late"])
	}

	// D103 — a self-mark is its own list until the desk presses a button, and
	// the registration is still pending (nobody has accepted it yet).
	rec, needs := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=self_late", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("self-late filter: got %d; body=%v", rec.Code, needs)
	}
	if got, _ := needs["registrations"].([]any); len(got) != 1 {
		t.Fatalf("self-late filter = %v, want the one self-marked player", needs["registrations"])
	}
	rec, chase := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=late", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("late filter: got %d; body=%v", rec.Code, chase)
	}
	if got, _ := chase["registrations"].([]any); len(got) != 0 {
		t.Fatalf("late filter = %v, want empty before the desk presses", chase["registrations"])
	}
	rec, stillPending := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=pending", "", admin)
	if rec.Code != http.StatusOK || len(stillPending["registrations"].([]any)) != 1 {
		t.Fatalf("pending filter: got %d; body=%v", rec.Code, stillPending)
	}
	rec, notAccepted := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=accepted", "", admin)
	if rec.Code != http.StatusOK || len(notAccepted["registrations"].([]any)) != 0 {
		t.Fatalf("accepted filter: got %d; body=%v", rec.Code, notAccepted)
	}

	// A second press is refused rather than silently re-marking.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/arriving-late", "", player); rec.Code != http.StatusConflict {
		t.Fatalf("second press: got %d, want 409", rec.Code)
	}

	// Another account cannot mark this registration.
	other := registerToken(t, h, "other@example.com", "other_one")
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/arriving-late", "", other); rec.Code != http.StatusNotFound {
		t.Fatalf("other account: got %d, want 404", rec.Code)
	}

	// D100 — the desk verifies the same row as Arriving Late. The mark stays,
	// the row stops needing verification, and the desk press is the one that
	// tries the bracket add (no bracket is linked here, so it is deferred to
	// the sync rather than failing the verification).
	rec, confirmed := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", `{"mark":"arriving_late"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("desk confirm: got %d; body=%v", rec.Code, confirmed)
	}
	rec, after := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("queue after confirm: got %d; body=%v", rec.Code, after)
	}
	afterRows, _ := after["registrations"].([]any)
	afterRow, _ := afterRows[0].(map[string]any)
	if afterRow["arriving_late"] != true || afterRow["self_late"] != false {
		t.Fatalf("after confirm: arriving_late = %v, self_late = %v; want true/false",
			afterRow["arriving_late"], afterRow["self_late"])
	}
	// D102 — verified late, still unpaid until they arrive at the table.
	if afterRow["paid"] != false {
		t.Fatalf("after late confirm: paid = %v, want false", afterRow["paid"])
	}
	// The desk press moves the row from `self_late`/`pending` to `late`/
	// `accepted`.
	rec, deskLate := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=late", "", admin)
	if rec.Code != http.StatusOK || len(deskLate["registrations"].([]any)) != 1 {
		t.Fatalf("late filter after confirm: got %d; body=%v", rec.Code, deskLate)
	}
	rec, acceptedNow := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=accepted", "", admin)
	if rec.Code != http.StatusOK || len(acceptedNow["registrations"].([]any)) != 1 {
		t.Fatalf("accepted filter after confirm: got %d; body=%v", rec.Code, acceptedNow)
	}
	// The arrival press settles the fee and upgrades the mark.
	rec, arrived := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regID+"/confirm", `{"mark":"verified"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("arrival confirm: got %d; body=%v", rec.Code, arrived)
	}
	arrivedReg, _ := arrived["registration"].(map[string]any)
	if arrivedReg["paid"] != true || arrivedReg["arriving_late"] != false {
		t.Fatalf("after arrival: paid = %v, arriving_late = %v; want true/false",
			arrivedReg["paid"], arrivedReg["arriving_late"])
	}
	rec, selfAfter := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=self_late", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("self-late filter after confirm: got %d; body=%v", rec.Code, selfAfter)
	}
	if got, _ := selfAfter["registrations"].([]any); len(got) != 0 {
		t.Fatalf("self-late filter after confirm = %v, want empty", selfAfter["registrations"])
	}

	// The day after, even a fresh registration cannot mark itself late.
	nextDay := `{"season_id":"` + seasonID + `","name":"Tomorrow Cup","date":"` + ts(time.Now().Add(48*time.Hour)) +
		`","location":"Bandung","price_idr":50000,"status":"open","is_rated":true,"challonge_url":null}`
	rec, tomorrow := doJSON(t, h, http.MethodPost, "/api/events", nextDay, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create tomorrow event: got %d; body=%v", rec.Code, tomorrow)
	}
	tomorrowID, _ := tomorrow["id"].(string)
	rec, tomorrowReg := doJSON(t, h, http.MethodPost, "/api/events/"+tomorrowID+"/register", "", player)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register tomorrow: got %d; body=%v", rec.Code, tomorrowReg)
	}
	tr, _ := tomorrowReg["registration"].(map[string]any)
	trID, _ := tr["id"].(string)
	if tr["can_mark_late"] != false {
		t.Fatalf("can_mark_late = %v, want false before the event day", tr["can_mark_late"])
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+trID+"/arriving-late", "", player); rec.Code != http.StatusConflict {
		t.Fatalf("early mark: got %d, want 409", rec.Code)
	}
}
