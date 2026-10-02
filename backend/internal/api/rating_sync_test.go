package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
)

// AC-R10.5 (HTTP): an admin POSTs the event's finished bracket matches into the
// season's RP; the route is admin-only and reports what it did.
func TestSyncRatings_HTTP(t *testing.T) {
	fake := &fakeR6API{
		participants: []bracket.Participant{{ID: 1, Name: "alice"}, {ID: 2, Name: "bob"}},
		matches: []bracket.Match{
			{ID: "1", Round: 1, State: "complete", Scores: "4 - 1",
				Player1ID: i64p(1), Player2ID: i64p(2), WinnerID: i64p(1)},
			{ID: "2", Round: 1, State: "open", Scores: "2 - 1",
				Player1ID: i64p(1), Player2ID: i64p(2)},
		},
	}
	h, st, _ := newR6App(t, fake)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	registerToken(t, h, "alice@example.com", "alice")
	registerToken(t, h, "bob@example.com", "bob")
	seasonID := createSeason(t, h, admin)

	ctx := context.Background()
	url := "https://challonge.com/twostage"
	ev, err := st.CreateEvent(ctx, domain.Event{
		ID: "ev-sync", SeasonID: seasonID, Name: "Ranked Cup",
		Date: time.Now().Add(48 * time.Hour), Status: domain.EventStatusOpen,
		DeckSize: 1, IsRated: true, ChallongeURL: &url, ChallongeTournamentID: "99",
	})
	if err != nil {
		t.Fatalf("seed event: %v", err)
	}
	// Link both Challonge participants to accounts the way the QR add does (R6).
	for _, link := range []struct{ username, pid string }{{"alice", "1"}, {"bob", "2"}} {
		u, err := st.GetUserByUsername(ctx, link.username)
		if err != nil {
			t.Fatalf("user %s: %v", link.username, err)
		}
		if _, err := st.CreateRegistration(ctx, domain.Registration{
			ID: id.New(), EventID: ev.ID, UserID: u.ID,
			Status: domain.RegStatusAddedToBracket, ChallongeParticipantID: link.pid,
			ProofCode: id.New(), CreatedAt: time.Now(),
		}); err != nil {
			t.Fatalf("link %s: %v", link.username, err)
		}
	}

	// Anonymous and non-admin callers are rejected.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no auth: got %d, want 401", rec.Code)
	}
	player := registerToken(t, h, "carol@example.com", "carol")
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin: got %d, want 403", rec.Code)
	}

	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync: got %d; body=%v", rec.Code, body)
	}
	if body["applied"] != float64(1) || body["completed"] != float64(1) || body["players"] != float64(2) {
		t.Fatalf("body = %v, want 1 applied / 1 completed / 2 players", body)
	}
	if body["bracket_url"] != url {
		t.Fatalf("bracket_url = %v", body["bracket_url"])
	}
	if msg, _ := body["message"].(string); msg == "" {
		t.Fatalf("message is empty: %v", body)
	}
	if guests, _ := body["guests"].([]any); len(guests) != 0 {
		t.Fatalf("guests = %v, want none", guests)
	}

	// Both players now carry a rated game; re-running changes nothing.
	alice, err := st.GetUserByUsername(ctx, "alice")
	if err != nil {
		t.Fatalf("alice: %v", err)
	}
	got, err := st.GetPlayerRating(ctx, seasonID, alice.ID)
	if err != nil {
		t.Fatalf("alice rating: %v", err)
	}
	if got.Rating != 1220 || got.Games != 1 {
		t.Fatalf("alice = %+v, want 1220 after one game", got)
	}
	_, again := doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", admin)
	if again["applied"] != float64(0) || again["already_rated"] != float64(1) {
		t.Fatalf("re-sync = %v, want 0 applied / 1 already rated", again)
	}
	if after, err := st.GetPlayerRating(ctx, seasonID, alice.ID); err != nil || after.Rating != 1220 || after.Games != 1 {
		t.Fatalf("alice after re-sync = %+v (err %v), want unchanged", after, err)
	}

	// An unknown event is a 404, not a 500.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/admin/events/nope/sync-ratings", "", admin); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown event: got %d, want 404", rec.Code)
	}

	// Guard against an accidental ratings row for the unlinked player.
	carol, err := st.GetUserByUsername(ctx, "carol")
	if err != nil {
		t.Fatalf("carol: %v", err)
	}
	if _, err := st.GetPlayerRating(ctx, seasonID, carol.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("carol rating = %v, want ErrNotFound", err)
	}
}
