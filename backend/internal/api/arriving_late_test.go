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

	// A second press is refused rather than silently re-marking.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/arriving-late", "", player); rec.Code != http.StatusConflict {
		t.Fatalf("second press: got %d, want 409", rec.Code)
	}

	// Another account cannot mark this registration.
	other := registerToken(t, h, "other@example.com", "other_one")
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/arriving-late", "", other); rec.Code != http.StatusNotFound {
		t.Fatalf("other account: got %d, want 404", rec.Code)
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
