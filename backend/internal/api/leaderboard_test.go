package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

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
	match := domain.MatchResult{
		ID: id.New(), SeasonID: seasonID, Source: "seed", ExternalID: id.New(),
		A: domain.MatchSide{UserID: u.ID, Name: username}, CreatedAt: time.Now(),
	}
	err := st.RecordMatch(ctx, match, []domain.PlayerRating{{
		SeasonID: seasonID, UserID: u.ID, Rating: rp,
		Games: games, Wins: games, UpdatedAt: time.Now(),
	}})
	if err != nil {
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
}

// A named season that does not exist is a 404, not an empty board.
func TestLeaderboardUnknownSeason(t *testing.T) {
	h, _ := newApp(t)
	rec, _ := doJSON(t, h, http.MethodGet, "/api/leaderboard?season_id=nope", "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown season: got %d, want 404", rec.Code)
	}
}
