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

// createPastSeason makes a closed season ("2025-1") so a test has a second,
// older board to switch to.
func createPastSeason(t *testing.T, h http.Handler, adminTok string) string {
	t.Helper()
	body := `{"name":"2025-1","starts_at":"` + ts(time.Now().AddDate(-1, 0, 0)) +
		`","ends_at":"` + ts(time.Now().AddDate(0, -6, 0)) + `"}`
	rec, parsed := doJSON(t, h, http.MethodPost, "/api/seasons", body, adminTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create past season: got %d; body=%v", rec.Code, parsed)
	}
	id, _ := parsed["id"].(string)
	if id == "" {
		t.Fatal("past season id missing")
	}
	return id
}

// AC-R9.4/D76 — only the latest board is public. Naming a season is
// account-only (the signed-in dropdown is the one caller allowed to do it), and
// the season list it reads is login-only too.
func TestLeaderboardNamedSeasonIsAccountOnly(t *testing.T) {
	h, st := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	playerTok := registerToken(t, h, "player@example.com", "player")

	pastID := createPastSeason(t, h, adminTok)
	currentID := createSeason(t, h, adminTok)
	seedRanked(t, st, currentID, "current_player", 1300, rating.CalibrationGames)
	seedRanked(t, st, pastID, "past_player", 1500, rating.CalibrationGames)

	// No season named: the current board, public and shareable.
	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("anonymous latest board: got %d, want 200", rec.Code)
	}
	if season, _ := body["season"].(map[string]any); season == nil || season["name"] != "2026-1" {
		t.Errorf("anonymous board season = %v, want the current 2026-1", body["season"])
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=30" {
		t.Errorf("latest board Cache-Control = %q, want the public snapshot", cc)
	}

	// Naming a season without a token is refused.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/leaderboard?season_id="+pastID, "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous named season: got %d, want 401", rec.Code)
	}

	// A signed-in caller gets that season, from its own memoized board.
	rec, body = doJSON(t, h, http.MethodGet, "/api/leaderboard?season_id="+pastID, "", playerTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("signed-in named season: got %d, want 200; body=%v", rec.Code, body)
	}
	if season, _ := body["season"].(map[string]any); season == nil || season["name"] != "2025-1" {
		t.Errorf("named board season = %v, want 2025-1", body["season"])
	}
	bands, _ := body["bands"].([]any)
	if len(bands) == 0 {
		t.Fatalf("named board has no bands")
	}
	topPlayers, _ := bands[0].(map[string]any)["players"].([]any)
	if len(topPlayers) != 1 {
		t.Fatalf("named board top band holds %d players, want 1", len(topPlayers))
	}
	if top, _ := topPlayers[0].(map[string]any); top["username"] != "past_player" {
		t.Errorf("named board top = %v, want past_player", top)
	}
	// A gated, per-season response must not land in a shared cache.
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=30" {
		t.Errorf("named board Cache-Control = %q, want private", cc)
	}

	// The season list itself is signed-in chrome.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/seasons", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous season list: got %d, want 401", rec.Code)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/seasons", "", playerTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("signed-in season list: got %d, want 200; body=%v", rec.Code, body)
	}
	if seasons, _ := body["seasons"].([]any); len(seasons) != 2 {
		t.Errorf("season list = %d entries, want 2", len(seasons))
	}
}

// AC-R9.7/D77 — an admin chooses the season the public board and default reads
// show. The pin is what the bare endpoint resolves; clearing it returns to the
// date-based current season. Only an admin may read or change it.
func TestAdminPinsDefaultSeason(t *testing.T) {
	h, st := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	playerTok := registerToken(t, h, "player@example.com", "player")
	pastID := createPastSeason(t, h, adminTok)
	currentID := createSeason(t, h, adminTok)
	seedRanked(t, st, currentID, "current_player", 1300, rating.CalibrationGames)
	seedRanked(t, st, pastID, "past_player", 1500, rating.CalibrationGames)

	// The setting is admin-only, in both directions.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/settings", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous settings: got %d, want 401", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/settings", "", playerTok); rec.Code != http.StatusForbidden {
		t.Errorf("participant settings: got %d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/admin/settings",
		`{"default_season_id":"`+pastID+`"}`, playerTok); rec.Code != http.StatusForbidden {
		t.Errorf("participant pin: got %d, want 403", rec.Code)
	}

	// Automatic: no pin, and the effective season is the date-based current one.
	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/settings", "", adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settings: got %d; body=%v", rec.Code, body)
	}
	if body["default_season_id"] != "" {
		t.Errorf("default_season_id = %v, want empty before a pin", body["default_season_id"])
	}
	if eff, _ := body["effective_season"].(map[string]any); eff == nil || eff["name"] != "2026-1" {
		t.Errorf("effective season = %v, want 2026-1", body["effective_season"])
	}

	// Pinning an unknown season is a 404, not a stored bad id.
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/admin/settings",
		`{"default_season_id":"nope"}`, adminTok); rec.Code != http.StatusNotFound {
		t.Errorf("unknown pin: got %d, want 404", rec.Code)
	}

	// Pin the older season: both the setting and the public board follow it.
	rec, body = doJSON(t, h, http.MethodPut, "/api/admin/settings",
		`{"default_season_id":"`+pastID+`"}`, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("pin: got %d; body=%v", rec.Code, body)
	}
	if body["default_season_id"] != pastID {
		t.Errorf("default_season_id = %v, want %s", body["default_season_id"], pastID)
	}
	if eff, _ := body["effective_season"].(map[string]any); eff == nil || eff["name"] != "2025-1" {
		t.Errorf("effective season = %v, want 2025-1", body["effective_season"])
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("public board after pin: got %d", rec.Code)
	}
	if season, _ := body["season"].(map[string]any); season == nil || season["name"] != "2025-1" {
		t.Errorf("public board season = %v, want the pinned 2025-1", body["season"])
	}
	if bands, _ := body["bands"].([]any); len(bands) == 0 {
		t.Fatal("pinned board has no bands")
	} else if topPlayers, _ := bands[0].(map[string]any)["players"].([]any); len(topPlayers) != 1 {
		t.Fatalf("pinned board top band holds %d players, want 1", len(topPlayers))
	} else if top, _ := topPlayers[0].(map[string]any); top["username"] != "past_player" {
		t.Errorf("pinned board top = %v, want past_player", top)
	}

	// Clearing the pin returns the public board to the current season.
	if rec, body := doJSON(t, h, http.MethodPut, "/api/admin/settings",
		`{"default_season_id":""}`, adminTok); rec.Code != http.StatusOK || body["default_season_id"] != "" {
		t.Fatalf("clear pin: got %d; body=%v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if season, _ := body["season"].(map[string]any); season == nil || season["name"] != "2026-1" {
		t.Errorf("board after clearing the pin = %v, want 2026-1", body["season"])
	}
}

// A fresh install has no seasons: the settings read still answers, with an
// empty pin and no effective season, rather than a 404 on the admin card.
func TestAdminSettingsWithNoSeasons(t *testing.T) {
	h, _ := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/settings", "", adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings without seasons: got %d, want 200", rec.Code)
	}
	if body["default_season_id"] != "" {
		t.Errorf("default_season_id = %v, want empty", body["default_season_id"])
	}
	if body["effective_season"] != nil {
		t.Errorf("effective_season = %v, want null", body["effective_season"])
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
	everyone, _ := body["everyone"].(map[string]any)
	if everyone == nil || everyone["players"] != float64(0) {
		t.Errorf("everyone = %v, want a well-formed empty view", body["everyone"])
	}
	if rows, _ := everyone["calibrating"].([]any); len(rows) != 0 {
		t.Errorf("calibrating = %d, want 0", len(rows))
	}
}

// AC-R9.3/D74 — two views over one payload. `bands` is the official board:
// calibrated players only. `everyone` ranks calibrated + provisional players
// together, marks the provisional rows, and keeps players under five games in
// an unranked list with a null rating.
func TestLeaderboardTwoViews(t *testing.T) {
	h, st := newApp(t)
	adminTok := registerToken(t, h, "admin@example.com", "admin")
	seasonID := createSeason(t, h, adminTok)

	seedRanked(t, st, seasonID, "ranked", 1300, rating.CalibrationGames)
	seedRanked(t, st, seasonID, "provisional", 1350, rating.CalibrationGames-1)
	seedRanked(t, st, seasonID, "hidden", 1200, rating.RatingVisibleGames-1)

	rec, body := doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: got %d, want 200; body=%v", rec.Code, body)
	}
	if body["players"] != float64(1) {
		t.Errorf("players = %v, want 1 (calibrated only)", body["players"])
	}
	official, _ := body["bands"].([]any)
	officialPlayers, _ := official[0].(map[string]any)["players"].([]any)
	if len(officialPlayers) != 1 {
		t.Fatalf("official top band holds %d, want 1", len(officialPlayers))
	}
	if top := officialPlayers[0].(map[string]any); top["username"] != "ranked" || top["provisional"] != false {
		t.Errorf("official top = %v, want ranked and not provisional", top)
	}

	everyone, _ := body["everyone"].(map[string]any)
	if everyone["players"] != float64(2) {
		t.Errorf("everyone players = %v, want 2 (visible RP only)", everyone["players"])
	}
	bands, _ := everyone["bands"].([]any)
	placed := make([]any, 0, 2)
	for _, raw := range bands {
		band, _ := raw.(map[string]any)
		ps, _ := band["players"].([]any)
		placed = append(placed, ps...)
	}
	if len(placed) != 2 {
		t.Fatalf("everyone bands hold %d players, want 2", len(placed))
	}
	first := placed[0].(map[string]any)
	if first["username"] != "provisional" || first["rating"] != float64(1350) || first["rank"] != float64(1) {
		t.Errorf("everyone rank 1 = %v, want provisional at 1350", first)
	}
	if first["provisional"] != true {
		t.Errorf("everyone rank 1 should be marked provisional: %v", first)
	}
	second := placed[1].(map[string]any)
	if second["username"] != "ranked" || second["rank"] != float64(2) || second["provisional"] != false {
		t.Errorf("everyone rank 2 = %v, want ranked at placement 2", second)
	}

	rows, _ := everyone["calibrating"].([]any)
	if len(rows) != 1 {
		t.Fatalf("calibrating = %d, want the hidden player", len(rows))
	}
	hiddenRow, _ := rows[0].(map[string]any)
	if hiddenRow["username"] != "hidden" || hiddenRow["rating"] != nil {
		t.Errorf("hidden row = %v, want a null rating", hiddenRow)
	}
	if hiddenRow["rating_visible"] != false || hiddenRow["provisional"] != false {
		t.Errorf("hidden flags = %v/%v, want false/false", hiddenRow["rating_visible"], hiddenRow["provisional"])
	}
	if hiddenRow["games_to_rating"] != float64(1) {
		t.Errorf("games_to_rating = %v, want 1", hiddenRow["games_to_rating"])
	}
	if _, ok := hiddenRow["rank"]; ok {
		t.Errorf("calibrating row carries a rank: %v", hiddenRow)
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

// A named season that does not exist is a 404, not an empty board. (Naming any
// season needs a token — D76 — so the caller is signed in.)
func TestLeaderboardUnknownSeason(t *testing.T) {
	h, _ := newApp(t)
	tok := registerToken(t, h, "admin@example.com", "admin")
	rec, _ := doJSON(t, h, http.MethodGet, "/api/leaderboard?season_id=nope", "", tok)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown season: got %d, want 404", rec.Code)
	}
}
