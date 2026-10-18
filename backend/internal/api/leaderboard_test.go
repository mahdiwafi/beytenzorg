package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

// seedRanked creates a player and adds their season row to the store's ratings,
// so the board has something to rank.
func seedRanked(t *testing.T, st *store.MemoryStore, seasonID, username string, rp float64, games int) {
	t.Helper()
	ctx := context.Background()
	u := domain.User{
		ID: id.New(), Email: username + "@example.com",
		Username: username, Role: domain.RoleParticipant,
	}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
	rows, err := st.ListSeasonRatings(ctx, seasonID)
	if err != nil {
		t.Fatalf("seed rating %s: %v", username, err)
	}
	rows = append(rows, domain.PlayerRating{
		SeasonID: seasonID, UserID: u.ID, Rating: rp,
		Games: games, Wins: games, UpdatedAt: time.Now(),
	})
	if err := st.ReplaceSeasonRatings(ctx, seasonID, rows); err != nil {
		t.Fatalf("seed rating %s: %v", username, err)
	}
}

// AC-R9.3/D20 — the homepage leaderboard is public: no token, and it resolves
// the current season when none is named.
func TestLeaderboardIsPublic(t *testing.T) {
	h, st := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	seasonID := createSeason(t, h, adminTok)

	seedRanked(t, st, seasonID, "first", 1360, rating.CalibrationGames)
	seedRanked(t, st, seasonID, "second", 1240, rating.CalibrationGames)
	seedRanked(t, st, seasonID, "third", 1180, rating.CalibrationGames)

	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("anonymous leaderboard: got %d, want 200; body=%v", rec.Code, body)
	}
	if got := body["players"]; got != float64(3) {
		t.Fatalf("players = %v, want 3", got)
	}
	season, _ := body["season"].(map[string]any)
	if season == nil || season["name"] != "2026-1" {
		t.Fatalf("season = %v, want the current season", body["season"])
	}
	bands, _ := body["bands"].([]any)
	if len(bands) != 3 {
		t.Fatalf("bands = %d, want 3", len(bands))
	}
	firstBand, _ := bands[0].(map[string]any)
	if firstBand["label"] != "Top 20%" || firstBand["awarded"] != true {
		t.Errorf("band 0 = %v, want an awarded Top 20%%", firstBand)
	}
	lastBand, _ := bands[2].(map[string]any)
	if lastBand["label"] != "Participant" || lastBand["awarded"] != false {
		t.Errorf("band 2 = %v, want an unawarded Participant band", lastBand)
	}
	players, _ := firstBand["players"].([]any)
	if len(players) != 1 {
		t.Fatalf("top band holds %d players, want 1 (ceil(20%% of 3))", len(players))
	}
	top, _ := players[0].(map[string]any)
	if top["username"] != "first" || top["rating"] != float64(1360) || top["rank"] != float64(1) {
		t.Errorf("top row = %v, want first at 1360", top)
	}
	if top["top10"] != true {
		t.Errorf("rank 1 should be highlighted: %v", top)
	}
}

// An empty season still serves a well-formed board rather than an error.
func TestLeaderboardEmptySeason(t *testing.T) {
	h, _ := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	createSeason(t, h, adminTok)

	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty leaderboard: got %d, want 200; body=%v", rec.Code, body)
	}
	if got := body["players"]; got != float64(0) {
		t.Fatalf("players = %v, want 0", got)
	}
	bands, _ := body["bands"].([]any)
	if len(bands) != 3 {
		t.Fatalf("bands = %d, want 3 even when nobody is ranked", len(bands))
	}
	for i, raw := range bands {
		band, _ := raw.(map[string]any)
		players, _ := band["players"].([]any)
		if len(players) != 0 {
			t.Errorf("band %d holds %d players, want 0", i, len(players))
		}
	}
	calibrating, _ := body["calibrating"].([]any)
	if len(calibrating) != 0 {
		t.Errorf("calibrating = %d, want 0", len(calibrating))
	}
}

// AC-R9.3/D72 — the board shows the whole field: ranked players in the bands,
// and everyone still calibrating in a separate unranked list. A provisional
// player carries their RP; a player under five games carries null, so the API
// never publishes a number the player cannot see on their own profile.
func TestLeaderboardCalibratingList(t *testing.T) {
	h, st := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	seasonID := createSeason(t, h, adminTok)

	seedRanked(t, st, seasonID, "ranked", 1300, rating.CalibrationGames)
	seedRanked(t, st, seasonID, "provisional", 1250, rating.CalibrationGames-1)
	seedRanked(t, st, seasonID, "hidden", 1200, rating.RatingVisibleGames-1)

	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: got %d, want 200; body=%v", rec.Code, body)
	}
	if body["players"] != float64(1) {
		t.Errorf("players = %v, want 1 (calibrated only)", body["players"])
	}
	rows, _ := body["calibrating"].([]any)
	if len(rows) != 2 {
		t.Fatalf("calibrating = %d, want 2", len(rows))
	}

	first, _ := rows[0].(map[string]any)
	if first["username"] != "provisional" || first["rating"] != float64(1250) {
		t.Errorf("first = %v, want provisional at 1250", first)
	}
	if first["rating_visible"] != true || first["provisional"] != true {
		t.Errorf("provisional flags = %v/%v, want true/true", first["rating_visible"], first["provisional"])
	}
	if first["games_needed"] != float64(1) || first["games_to_rating"] != float64(0) {
		t.Errorf("provisional countdown = %v/%v, want 1/0", first["games_needed"], first["games_to_rating"])
	}
	if _, ok := first["rank"]; ok {
		t.Errorf("calibrating row carries a rank: %v", first)
	}

	second, _ := rows[1].(map[string]any)
	if second["username"] != "hidden" || second["rating"] != nil {
		t.Errorf("second = %v, want hidden with a null rating", second)
	}
	if second["rating_visible"] != false || second["provisional"] != false {
		t.Errorf("hidden flags = %v/%v, want false/false", second["rating_visible"], second["provisional"])
	}
	if second["games_to_rating"] != float64(1) {
		t.Errorf("games_to_rating = %v, want 1", second["games_to_rating"])
	}
}

// countingStore records how often the board's pool is read, so a test can tell
// a memoized answer from a recomputed one (AC-R9.6).
type countingStore struct {
	store.Store
	mu    sync.Mutex
	reads int
}

func (c *countingStore) ListSeasonRatings(ctx context.Context, seasonID string) ([]domain.PlayerRating, error) {
	c.mu.Lock()
	c.reads++
	c.mu.Unlock()
	return c.Store.ListSeasonRatings(ctx, seasonID)
}

func (c *countingStore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads
}

// AC-R9.6 — the board is a snapshot: a second read inside the cache window is
// served from the memo rather than the store, it carries an ETag and a
// Cache-Control, and a request presenting that tag gets a bodyless 304.
func TestLeaderboardIsAMemoizedSnapshot(t *testing.T) {
	mem := store.NewMemoryStore()
	counter := &countingStore{Store: mem}
	h := newAppWithStore(t, counter)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	seasonID := createSeason(t, h, adminTok)
	seedRanked(t, mem, seasonID, "first", 1360, rating.CalibrationGames)

	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: got %d; body=%v", rec.Code, body)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("the board carries no ETag")
	}
	if cc := rec.Header().Get("Cache-Control"); cc == "" {
		t.Error("the board carries no Cache-Control")
	}
	if got := counter.count(); got != 1 {
		t.Fatalf("store reads after the first request = %d, want 1", got)
	}

	// The second read is the memo, not another query.
	second, _ := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if second.Code != http.StatusOK || second.Body.String() != rec.Body.String() {
		t.Fatalf("second read differs from the first: %q vs %q", second.Body.String(), rec.Body.String())
	}
	if got := counter.count(); got != 1 {
		t.Fatalf("store reads after the second request = %d, want 1 (served from the memo)", got)
	}

	// A conditional request carrying the tag gets nothing back.
	req := httptest.NewRequest(http.MethodGet, "/api/leaderboard", nil)
	req.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, req)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("conditional read: got %d, want 304", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Errorf("304 carried a %d-byte body, want none", rec304.Body.Len())
	}
	if rec304.Header().Get("ETag") != etag {
		t.Errorf("304 ETag = %q, want %q", rec304.Header().Get("ETag"), etag)
	}
	if got := counter.count(); got != 1 {
		t.Fatalf("store reads after the 304 = %d, want 1", got)
	}
}

// A named season that does not exist is a 404, not an empty board.
func TestLeaderboardUnknownSeason(t *testing.T) {
	h, _ := newApp(t)
	rec, _ := doJSON(t, h, http.MethodGet, "/api/leaderboard?season_id=nope", "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown season: got %d, want 404", rec.Code)
	}
}
