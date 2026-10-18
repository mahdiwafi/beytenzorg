package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
)

// boardETag and boardPlayers read the public board the way a visitor does, so
// the sync test can see the memo being dropped (R9.6).
func boardETag(t *testing.T, h http.Handler) string {
	t.Helper()
	rec, _ := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: got %d, want 200", rec.Code)
	}
	return rec.Header().Get("ETag")
}

func boardPlayers(t *testing.T, h http.Handler) int {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: got %d; body=%v", rec.Code, body)
	}
	n, _ := body["players"].(float64)
	return int(n)
}

// AC-R10.5 (HTTP): an admin POSTs the event's finished bracket matches into the
// season's RP; the route is admin-only and reports what it did. The board moves
// only after that sync, which is also what invalidates the memoized read (R9.6).
func TestSyncRatings_HTTP(t *testing.T) {
	// Fifteen matches between the same two players, so both clear the
	// calibration gate and the board visibly moves; the last one starts
	// unfinished.
	fake := &fakeR6API{participants: []bracket.Participant{{ID: 1, Name: "alice"}, {ID: 2, Name: "bob"}}}
	for i := 1; i <= 15; i++ {
		winner := int64(1)
		if i%2 == 0 {
			winner = 2
		}
		fake.matches = append(fake.matches, bracket.Match{
			ID: strconv.Itoa(i), Round: i, State: "complete", Scores: "4 - 1",
			PlayOrder: int64(i), Player1ID: i64p(1), Player2ID: i64p(2), WinnerID: i64p(winner),
		})
	}
	fake.matches[14].State, fake.matches[14].WinnerID = "open", nil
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

	// The board is memoized, so read it before the sync: nothing is ranked, and
	// this read is what the sync's rebuild has to invalidate (R9.6).
	before := boardETag(t, h)
	if n := boardPlayers(t, h); n != 0 {
		t.Fatalf("players before the sync = %d, want 0", n)
	}

	// AC-R10.1 — the bracket still has an open match, so the sync is refused
	// with a 409 and records nothing at all.
	rec, body := doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", admin)
	if rec.Code != http.StatusConflict {
		t.Fatalf("unfinished bracket: got %d; body=%v", rec.Code, body)
	}
	if ms, err := st.ListMatchesBySeason(ctx, seasonID); err != nil || len(ms) != 0 {
		t.Fatalf("matches after a refused sync = %+v (err %v), want none", ms, err)
	}
	if n := boardPlayers(t, h); n != 0 {
		t.Fatalf("players after a refused sync = %d, want 0", n)
	}

	// The final match completes; the same sync now records the whole bracket.
	fake.matches[14].State, fake.matches[14].WinnerID = "complete", i64p(1)
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync: got %d; body=%v", rec.Code, body)
	}
	if body["applied"] != float64(15) || body["completed"] != float64(15) || body["players"] != float64(2) {
		t.Fatalf("body = %v, want 15 applied / 15 completed / 2 players", body)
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

	// AC-R10.5/R9.6 — fifteen games each is a full calibration, so the board
	// now carries both players; the ETag changed, proving the memo was dropped.
	alice, err := st.GetUserByUsername(ctx, "alice")
	if err != nil {
		t.Fatalf("alice: %v", err)
	}
	got, err := st.GetPlayerRating(ctx, seasonID, alice.ID)
	if err != nil {
		t.Fatalf("alice rating: %v", err)
	}
	if got.Games != 15 || got.Wins != 8 || got.Losses != 7 {
		t.Fatalf("alice = %+v, want 8-7 over 15 games", got)
	}
	if n := boardPlayers(t, h); n != 2 {
		t.Fatalf("players after the sync = %d, want 2", n)
	}
	if after := boardETag(t, h); after == before {
		t.Fatalf("ETag unchanged (%s) after a rebuild — the memo was not dropped", after)
	}

	// A re-sync of the finished bracket records nothing and moves nobody.
	_, again := doJSON(t, h, http.MethodPost, "/api/admin/events/"+ev.ID+"/sync-ratings", "", admin)
	if again["applied"] != float64(0) || again["already_rated"] != float64(15) || again["players"] != float64(0) {
		t.Fatalf("re-sync = %v, want 0 applied / 15 already rated / nobody moved", again)
	}
	if after, err := st.GetPlayerRating(ctx, seasonID, alice.ID); err != nil || after.Rating != got.Rating || after.Games != 15 {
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
