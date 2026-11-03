package api

import (
	"net/http"
	"testing"
	"time"
)

// D107 — a player signals "I'm at the desk" inside the event window; the desk
// filters to those still waiting without scanning a QR, and the signal never
// verifies or pays the player by itself.
func TestD107_MarkAtDeskHTTP(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	first := registerToken(t, h, "first@example.com", "blader_one")
	second := registerToken(t, h, "second@example.com", "blader_two")
	seasonID := createSeason(t, h, admin)

	eventJSON := `{"season_id":"` + seasonID + `","name":"Desk Cup","date":"` + ts(time.Now()) +
		`","location":"Bandung","price_idr":50000,"status":"open","is_rated":true,"challonge_url":null}`
	rec, evBody := doJSON(t, h, http.MethodPost, "/api/events", eventJSON, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, evBody)
	}
	eventID, _ := evBody["id"].(string)

	regIDs := map[string]string{}
	for name, tok := range map[string]string{"blader_one": first, "blader_two": second} {
		rec, regBody := doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", "", tok)
		if rec.Code != http.StatusCreated {
			t.Fatalf("register %s: got %d; body=%v", name, rec.Code, regBody)
		}
		reg, _ := regBody["registration"].(map[string]any)
		regIDs[name], _ = reg["id"].(string)
		if reg["can_mark_at_desk"] != true {
			t.Fatalf("%s can_mark_at_desk = %v, want true at the event start", name, reg["can_mark_at_desk"])
		}
		if reg["at_desk"] != false {
			t.Fatalf("%s at_desk = %v, want false before the press", name, reg["at_desk"])
		}
	}

	// No one has pressed yet.
	rec, empty := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=at_desk", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty at-desk filter: got %d; body=%v", rec.Code, empty)
	}
	if got, _ := empty["registrations"].([]any); len(got) != 0 {
		t.Fatalf("at-desk filter = %v, want empty", empty["registrations"])
	}

	// The second player presses first; the filtered list is the physical queue,
	// so the earliest arrival comes first.
	for _, name := range []string{"blader_two", "blader_one"} {
		rec, body := doJSON(t, h, http.MethodPost, "/api/registrations/"+regIDs[name]+"/at-desk", "", map[string]string{
			"blader_one": first, "blader_two": second,
		}[name])
		if rec.Code != http.StatusOK {
			t.Fatalf("mark %s at desk: got %d; body=%v", name, rec.Code, body)
		}
		reg, _ := body["registration"].(map[string]any)
		if reg["at_desk"] != true || reg["at_desk_at"] == nil {
			t.Fatalf("%s after press: at_desk = %v, at_desk_at = %v", name, reg["at_desk"], reg["at_desk_at"])
		}
		if reg["can_mark_at_desk"] != false {
			t.Fatalf("%s can_mark_at_desk = %v, want false after the press", name, reg["can_mark_at_desk"])
		}
		// The press is a signal, not a verification or a payment.
		if reg["checkin_mark"] != "" || reg["paid"] != false {
			t.Fatalf("%s after press: checkin_mark = %v, paid = %v; want empty/false",
				name, reg["checkin_mark"], reg["paid"])
		}
		if reg["can_mark_late"] != false {
			t.Fatalf("%s can_mark_late = %v, want false after the at-desk press", name, reg["can_mark_late"])
		}
	}

	rec, qBody := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=at_desk", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("at-desk filter: got %d; body=%v", rec.Code, qBody)
	}
	rows, _ := qBody["registrations"].([]any)
	if len(rows) != 2 {
		t.Fatalf("at-desk filter = %v, want both players", qBody["registrations"])
	}
	firstRow, _ := rows[0].(map[string]any)
	secondRow, _ := rows[1].(map[string]any)
	if firstRow["username"] != "blader_two" || secondRow["username"] != "blader_one" {
		t.Fatalf("at-desk order = %v then %v, want earliest arrival first",
			firstRow["username"], secondRow["username"])
	}
	if firstRow["at_desk"] != true || firstRow["awaiting_desk"] != true || firstRow["at_desk_at"] == nil {
		t.Fatalf("queue at-desk row = %v", firstRow)
	}

	// The press does not accept the player: the desk still has to do that.
	rec, pending := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=pending", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("pending filter: got %d; body=%v", rec.Code, pending)
	}
	if got, _ := pending["registrations"].([]any); len(got) != 2 {
		t.Fatalf("pending filter = %v, want both players still pre-desk", pending["registrations"])
	}

	// One press only, owner only.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+regIDs["blader_one"]+"/at-desk", "", first); rec.Code != http.StatusConflict {
		t.Fatalf("second press: got %d, want 409", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+regIDs["blader_one"]+"/at-desk", "", admin); rec.Code != http.StatusNotFound {
		t.Fatalf("other account: got %d, want 404", rec.Code)
	}

	// A Verified press finishes the at-desk stop: the row keeps the arrival
	// record but leaves the working set.
	rec, confirmed := doJSON(t, h, http.MethodPost, "/api/admin/registrations/"+regIDs["blader_one"]+"/confirm", `{"mark":"verified"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("desk confirm: got %d; body=%v", rec.Code, confirmed)
	}
	rec, after := doJSON(t, h, http.MethodGet, "/api/admin/events/"+eventID+"/registrations?filter=at_desk", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("at-desk filter after confirm: got %d; body=%v", rec.Code, after)
	}
	afterRows, _ := after["registrations"].([]any)
	if len(afterRows) != 1 {
		t.Fatalf("at-desk filter after confirm = %v, want only the unverified player", after["registrations"])
	}
	left, _ := afterRows[0].(map[string]any)
	if left["username"] != "blader_two" || left["awaiting_desk"] != true {
		t.Fatalf("row left in at-desk = %v", left)
	}

	// Outside the window the server refuses the press, not just the UI.
	futureJSON := `{"season_id":"` + seasonID + `","name":"Future Cup","date":"` + ts(time.Now().Add(48*time.Hour)) +
		`","location":"Bandung","price_idr":50000,"status":"open","is_rated":true,"challonge_url":null}`
	rec, future := doJSON(t, h, http.MethodPost, "/api/events", futureJSON, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create future event: got %d; body=%v", rec.Code, future)
	}
	futureID, _ := future["id"].(string)
	rec, futureReg := doJSON(t, h, http.MethodPost, "/api/events/"+futureID+"/register", "", first)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register future: got %d; body=%v", rec.Code, futureReg)
	}
	fReg, _ := futureReg["registration"].(map[string]any)
	fRegID, _ := fReg["id"].(string)
	if fReg["can_mark_at_desk"] != false {
		t.Fatalf("future can_mark_at_desk = %v, want false", fReg["can_mark_at_desk"])
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+fRegID+"/at-desk", "", first); rec.Code != http.StatusConflict {
		t.Fatalf("future press: got %d, want 409", rec.Code)
	}

	pastJSON := `{"season_id":"` + seasonID + `","name":"Past Cup","date":"` + ts(time.Now().Add(-4*time.Hour)) +
		`","location":"Bandung","price_idr":50000,"status":"open","is_rated":true,"challonge_url":null}`
	rec, past := doJSON(t, h, http.MethodPost, "/api/events", pastJSON, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create past event: got %d; body=%v", rec.Code, past)
	}
	pastID, _ := past["id"].(string)
	rec, pastReg := doJSON(t, h, http.MethodPost, "/api/events/"+pastID+"/register", "", first)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register past: got %d; body=%v", rec.Code, pastReg)
	}
	pReg, _ := pastReg["registration"].(map[string]any)
	pRegID, _ := pReg["id"].(string)
	if pReg["can_mark_at_desk"] != false {
		t.Fatalf("past can_mark_at_desk = %v, want false", pReg["can_mark_at_desk"])
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/registrations/"+pRegID+"/at-desk", "", first); rec.Code != http.StatusConflict {
		t.Fatalf("past press: got %d, want 409", rec.Code)
	}
}
