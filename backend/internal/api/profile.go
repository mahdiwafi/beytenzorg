package api

import (
	"net/http"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/profile"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// handleProfile serves one player's identity card (R11.1). Login-only: the
// board is the single public surface and a guest has no profile at all (R11.4).
// The same endpoint serves a player's own profile and everyone else's.
func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	seasonID, err := s.seasonID(r)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	p, err := s.profileSvc.Profile(r.Context(), seasonID, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profileView(p)})
}

// handlePlayerMatches serves a player's match history, newest first (R11.2).
func (s *Server) handlePlayerMatches(w http.ResponseWriter, r *http.Request) {
	seasonID, err := s.seasonID(r)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	entries, err := s.profileSvc.History(r.Context(), seasonID, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, map[string]any{
			"id":               e.MatchID,
			"opponent":         e.Opponent,
			"opponent_user_id": e.OpponentUserID,
			"result":           e.Result,
			"rp_delta":         e.RPDelta, // null for a match recorded before it was stored
			"event_id":         e.EventID,
			"event_name":       e.EventName,
			"stage":            e.Stage,
			"date":             e.Date,
			"played_at":        playedAtView(e.PlayedAt),
			"points_for":       e.PointsFor,
			"points_against":   e.PointsAgainst,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": out})
}

// playedAtView renders the bracket's recorded time, or null on a row that has
// none (recorded before timestamps were stored). The client then falls back to
// the event date it already shows (R11.2).
func playedAtView(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// handleUploadAvatar sets the signed-in player's avatar (R11.3). It takes the
// same multipart `photo` field, and the same validation, as a deck photo.
func (s *Server) handleUploadAvatar(w http.ResponseWriter, r *http.Request) {
	photo, ok := readPhotoFile(w, r)
	if !ok {
		return
	}
	userID := currentUser(r).Subject
	if err := s.profileSvc.SetAvatar(r.Context(), userID, photo); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":    "avatar updated",
		"avatar_url": standings.AvatarPath(userID, true),
	})
}

// handleAvatar serves a player's avatar to a signed-in caller (D75). The board
// is public, but the image is not: the client fetches it with its bearer token
// and falls back to initials for a signed-out visitor. No avatar is a plain
// 404, which the client answers with its placeholder.
func (s *Server) handleAvatar(w http.ResponseWriter, r *http.Request) {
	photo, ct, err := s.profileSvc.Avatar(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	// Private for a day: the bytes change only when the player uploads again,
	// and the browser appends its own version to the URL when it does. It is
	// auth-gated, so a shared cache must not keep it.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(photo)
}

// profileView renders the identity card. RP appears once it is earned (five
// rated games) and carries a Provisional flag until the player is ranked
// (fifteen); rank and band stay null until then. A player who has not yet
// reached five games gets how many are still needed — never a made-up RP
// (AC-R11.1/D72).
func profileView(p profile.Profile) map[string]any {
	view := map[string]any{
		"user_id":         p.UserID,
		"username":        p.Username,
		"avatar_url":      p.AvatarPath,
		"season":          seasonView(p.Season),
		"rating_visible":  p.RatingVisible,
		"calibrated":      p.Calibrated,
		"provisional":     p.Provisional,
		"rating":          nil,
		"rank":            nil,
		"band":            "",
		"games_needed":    p.GamesNeeded,
		"games_to_rating": p.GamesToRating,
		"games":           p.Games,
		"wins":            p.Wins,
		"losses":          p.Losses,
		"draws":           p.Draws,
		"win_percent":     p.WinPercent,
	}
	if p.RatingVisible {
		view["rating"] = rating.DisplayRating(p.Rating)
	}
	if p.Calibrated {
		view["rank"] = p.Rank
		view["band"] = p.Band
	}
	return view
}
