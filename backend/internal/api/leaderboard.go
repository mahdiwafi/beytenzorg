package api

import (
	"net/http"

	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// handleLeaderboard serves the season's public standings (D20/R9) — the payload
// behind the homepage. No token is required: the leaderboard is public, and an
// anonymous visitor sees exactly what a signed-in one does.
//
// `?season_id=` selects a season; omitted, it serves the current one (the same
// resolution the public event list uses).
func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	seasonID := r.URL.Query().Get("season_id")
	if seasonID == "" {
		cur, err := s.eventsSvc.CurrentSeason(r.Context())
		if err != nil {
			writeDomainError(w, err)
			return
		}
		seasonID = cur.ID
	}
	board, err := s.standingsSvc.Leaderboard(r.Context(), seasonID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, leaderboardView(board))
}

// leaderboardView renders the standings. Ratios are rounded to the player-facing
// integer here; the engine keeps floats so rounding never compounds (R8).
func leaderboardView(b standings.Leaderboard) map[string]any {
	bands := make([]map[string]any, 0, len(b.Bands))
	for _, band := range b.Bands {
		players := make([]map[string]any, 0, len(band.Players))
		for _, p := range band.Players {
			players = append(players, map[string]any{
				"rank":     p.Rank,
				"user_id":  p.UserID,
				"username": p.Username,
				"rating":   rating.DisplayRating(p.Rating),
				"wins":     p.Wins,
				"losses":   p.Losses,
				"draws":    p.Draws,
				"games":    p.Games,
				"top10":    p.Top10,
			})
		}
		bands = append(bands, map[string]any{
			"label":   band.Label,
			"awarded": band.Awarded,
			"players": players,
		})
	}
	return map[string]any{
		"season":  seasonView(b.Season),
		"players": b.NumPlayers,
		"bands":   bands,
	}
}
