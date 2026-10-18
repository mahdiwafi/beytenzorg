package api

import (
	"fmt"
	"net/http"

	"github.com/mahdiwafi/beytenzorg/backend/internal/ratingsync"
)

// R10 — fold an event's finished Challonge matches into the season's Rank
// Points. Admin-triggered and idempotent: re-running never double-counts a
// match (R9.2), so it doubles as the "did everything get in?" repair button.
func (s *Server) handleSyncRatings(w http.ResponseWriter, r *http.Request) {
	stats, err := s.ratingSync.SyncEventResults(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	// The sync rebuilt a season, so the memoized board is stale (R9.6/D59).
	s.boards.Clear()
	writeJSON(w, http.StatusOK, syncRatingsView(stats))
}

func syncRatingsView(stats ratingsync.Stats) map[string]any {
	guests := stats.Guests
	if guests == nil {
		guests = []string{}
	}
	return map[string]any{
		"bracket_url":   stats.BracketURL,
		"matches":       stats.Matches,
		"completed":     stats.Completed,
		"applied":       stats.Applied,
		"already_rated": stats.AlreadyRated,
		"draws":         stats.Draws,
		"removed":       stats.Removed,
		"skipped":       stats.Skipped,
		"players":       stats.Players,
		"guests":        guests,
		"message":       syncRatingsMessage(stats),
	}
}

// syncRatingsMessage is the one-line banner the admin sees after a sync.
func syncRatingsMessage(stats ratingsync.Stats) string {
	guestNote := ""
	if len(stats.Guests) > 0 {
		guestNote = fmt.Sprintf(" %d guest(s) played at the anchor rating (not ranked): %s.",
			len(stats.Guests), joinNames(stats.Guests))
	}
	drawNote := ""
	if stats.Draws > 0 {
		drawNote = fmt.Sprintf(" %d scoreless/tied match(es) left unrated (no-shows).", stats.Draws)
	}
	if stats.Removed > 0 {
		drawNote += fmt.Sprintf(" Removed %d previously rated scoreless match(es).", stats.Removed)
	}
	switch {
	case stats.BracketURL == "":
		return "This event has no Challonge bracket yet — sync to the bracket first."
	case stats.Completed == 0:
		return fmt.Sprintf("No finished matches yet (%d on the bracket).%s", stats.Matches, guestNote)
	case stats.Applied > 0:
		return fmt.Sprintf("Rated %d match(es); the rebuild moved %d player(s).%s%s",
			stats.Applied, stats.Players, drawNote, guestNote)
	case stats.AlreadyRated > 0:
		return fmt.Sprintf("Checked %d match(es) already on record; the rebuild moved %d player(s).%s%s",
			stats.AlreadyRated, stats.Players, drawNote, guestNote)
	default:
		return fmt.Sprintf("Nothing to rate: %d finished match(es) were all unrated-able "+
			"(scoreless, byes, no winner, or guest vs guest).%s%s", stats.Skipped, drawNote, guestNote)
	}
}

// joinNames lists guests for the admin banner, capped so a long guest list
// cannot flood the card.
func joinNames(names []string) string {
	out := ""
	for i, n := range names {
		if i == 3 {
			return out + ", …"
		}
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}
