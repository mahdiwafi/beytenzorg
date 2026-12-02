package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// boardCache is the snapshot half of the board (R9.6/D59). The season's
// standings are a derived cache already; this memoizes the rendered response on
// top of it, so a burst of visitors costs one read of the store rather than one
// per request.
//
// There is deliberately no expiry: after this change a rebuild is the ONLY
// thing that can move a player's RP (R9.5), so "never recomputed between syncs"
// is literally true and a stale entry cannot exist. Every rebuild — and only a
// rebuild — calls Clear.
type boardCache struct {
	mu      sync.Mutex
	entries map[string]cachedBoard
}

type cachedBoard struct {
	etag string
	body []byte
}

func newBoardCache() *boardCache { return &boardCache{entries: map[string]cachedBoard{}} }

func (c *boardCache) get(seasonID string) (cachedBoard, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[seasonID]
	return entry, ok
}

func (c *boardCache) put(seasonID string, entry cachedBoard) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[seasonID] = entry
}

// Clear drops every memoized board. A rebuild rewrites a whole season's ratings
// and stamps every match, so it is cheaper — and safer — to forget them all
// than to work out which seasons moved.
func (c *boardCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]cachedBoard{}
}

// handleLeaderboard serves the season's public standings (D20/R9) — the payload
// behind the homepage. No token is required: the leaderboard is public, and an
// anonymous visitor sees exactly what a signed-in one does.
//
// The response carries an ETag and a short Cache-Control, and a request that
// presents the current tag gets a bodyless 304 (R9.6).
//
// D76: only the latest board is public. No `season_id` means the current
// season (the same resolution the public event list uses); naming a season is
// account-only, so the signed-in season dropdown cannot become a public door
// into every historical board. A named season is served private — it is
// gated, so a shared cache must not keep it.
func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	named := r.URL.Query().Get("season_id") != ""
	if named {
		token := bearerToken(r)
		if token == "" {
			writeErrorCode(w, http.StatusUnauthorized, "missing bearer token", "token_missing")
			return
		}
		if _, err := s.authSvc.VerifyToken(token); err != nil {
			writeErrorCode(w, http.StatusUnauthorized, "invalid or expired token", "token_invalid")
			return
		}
	}
	seasonID, err := s.seasonID(r)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	entry, err := s.board(r.Context(), seasonID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	cacheControl := "public, max-age=30"
	if named {
		cacheControl = "private, max-age=30"
	}
	w.Header().Set("ETag", entry.etag)
	w.Header().Set("Cache-Control", cacheControl)
	if ifNoneMatch(r.Header.Get("If-None-Match"), entry.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.body)
}

// handleAdminSettings reports which season the public board defaults to
// (R9.7/D77): the pin itself (`""` when automatic) and the season it currently
// resolves to, so the admin screen can say "Automatic — currently 2026-1".
func (s *Server) handleAdminSettings(w http.ResponseWriter, r *http.Request) {
	pinned, err := s.eventsSvc.DefaultSeasonID(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	effective, err := s.eventsSvc.DefaultSeason(r.Context())
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		writeDomainError(w, err)
		return
	}
	// A fresh install has no seasons yet: the pin is empty and so is the
	// effective season. The card says so instead of failing.
	var eff any
	if err == nil {
		eff = seasonView(effective)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"default_season_id": pinned,
		"effective_season":  eff,
	})
}

// handleSetAdminSettings pins that season ("" returns it to automatic).
func (s *Server) handleSetAdminSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DefaultSeasonID *string `json:"default_season_id"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.DefaultSeasonID == nil {
		writeError(w, http.StatusBadRequest, "default_season_id is required")
		return
	}
	if err := s.eventsSvc.SetDefaultSeason(r.Context(), *in.DefaultSeasonID); err != nil {
		writeDomainError(w, err)
		return
	}
	s.handleAdminSettings(w, r)
}

// board returns the season's rendered leaderboard, memoized (R9.6).
func (s *Server) board(ctx context.Context, seasonID string) (cachedBoard, error) {
	if entry, ok := s.boards.get(seasonID); ok {
		return entry, nil
	}
	board, err := s.standingsSvc.Leaderboard(ctx, seasonID)
	if err != nil {
		return cachedBoard{}, err
	}
	body, err := json.Marshal(leaderboardView(board))
	if err != nil {
		return cachedBoard{}, err
	}
	entry := cachedBoard{body: body, etag: etagFor(body)}
	s.boards.put(seasonID, entry)
	return entry, nil
}

// etagFor is a strong validator over the exact bytes we would send, so two
// responses share a tag if and only if they are identical (R9.6).
func etagFor(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// ifNoneMatch reports whether a client's If-None-Match covers our tag. It
// understands the comma-separated list and the `*` wildcard, which is all a
// browser sends.
func ifNoneMatch(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == etag || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

// leaderboardView renders the standings in both views (D74): `bands` is the
// official ranked board, and `everyone` is the placement preview that includes
// provisional players, marked. Ratios are rounded to the player-facing integer
// here; the engine keeps floats so rounding never compounds (R8).
func leaderboardView(b standings.Leaderboard) map[string]any {
	return map[string]any{
		"season":  seasonView(b.Season),
		"players": b.NumPlayers,
		"bands":   bandsView(b.Bands),
		"everyone": map[string]any{
			"players":     b.Everyone.NumPlayers,
			"bands":       bandsView(b.Everyone.Bands),
			"calibrating": calibratingView(b.Everyone.Calibrating),
		},
	}
}

func bandsView(bands []standings.Band) []map[string]any {
	out := make([]map[string]any, 0, len(bands))
	for _, band := range bands {
		players := make([]map[string]any, 0, len(band.Players))
		for _, p := range band.Players {
			players = append(players, map[string]any{
				"rank":            p.Rank,
				"user_id":         p.UserID,
				"username":        p.Username,
				"avatar_url":      p.AvatarPath, // "" when the player has none (R9.3)
				"rating":          rating.DisplayRating(p.Rating),
				"wins":            p.Wins,
				"losses":          p.Losses,
				"draws":           p.Draws,
				"games":           p.Games,
				"top10":           p.Top10,
				"provisional":     p.Provisional,
				"games_needed":    p.GamesNeeded,
				"games_to_rating": p.GamesToRating,
			})
		}
		out = append(out, map[string]any{
			"label":   band.Label,
			"awarded": band.Awarded,
			"players": players,
		})
	}
	return out
}

// calibratingView renders the unranked list. A row under five games carries a
// null rating, so the API never publishes a number the profile withholds.
func calibratingView(rows []standings.Row) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		var rp *int
		if p.RatingVisible {
			display := rating.DisplayRating(p.Rating)
			rp = &display
		}
		out = append(out, map[string]any{
			"user_id":         p.UserID,
			"username":        p.Username,
			"avatar_url":      p.AvatarPath,
			"rating":          rp,
			"rating_visible":  p.RatingVisible,
			"provisional":     p.Provisional,
			"wins":            p.Wins,
			"losses":          p.Losses,
			"draws":           p.Draws,
			"games":           p.Games,
			"games_needed":    p.GamesNeeded,
			"games_to_rating": p.GamesToRating,
		})
	}
	return out
}
