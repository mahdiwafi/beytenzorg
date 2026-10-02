// Package standings implements the season leaderboard (SPEC v2 §5, §7; R9):
// folding rated match results into per-season Rank Points, assigning percentile
// bands, and serving the public standings.
//
// It is the only place that reads the pure engine in internal/rating and the
// persistence in store, so the ranking rules stay in one file.
package standings

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

// TopHighlight is how many leading ranks the leaderboard emphasises (D24).
const TopHighlight = 10

// Band labels (D24/D35). The third band is the pool everyone lands in; it
// carries no award but is labelled so the leaderboard always renders as three
// headed sections.
const (
	BandLabelTop20       = "Top 20%"
	BandLabelTop60       = "Top 60%"
	BandLabelParticipant = "Participant"
)

// Cumulative band boundaries in percent (D24).
const (
	bandTop20Percent = 20
	bandTop60Percent = 60
)

// Service contains the standings use-cases (R8 result recording, R9 read).
type Service struct {
	st  store.Store
	now func() time.Time
}

// NewService wires a standings Service.
func NewService(st store.Store) *Service {
	return &Service{st: st, now: time.Now}
}

// Row is one leaderboard line.
type Row struct {
	Rank     int
	UserID   string
	Username string
	Rating   float64
	Wins     int
	Losses   int
	Draws    int
	Games    int
	Top10    bool
}

// Band is one percentile group of the leaderboard.
type Band struct {
	Label   string
	Awarded bool
	Players []Row
}

// Leaderboard is a season's standings (SPEC §5). NumPlayers is the percentile
// pool: RP-calibrated players only, never the raw headcount (D25).
type Leaderboard struct {
	Season     domain.Season
	NumPlayers int
	Bands      []Band
}

// Leaderboard ranks a season's calibrated players and splits them into bands.
// Only calibrated players appear; an uncalibrated player is not listed at all
// (D25).
func (s *Service) Leaderboard(ctx context.Context, seasonID string) (Leaderboard, error) {
	season, err := s.st.GetSeason(ctx, seasonID)
	if err != nil {
		return Leaderboard{}, err
	}
	all, err := s.st.ListSeasonRatings(ctx, seasonID)
	if err != nil {
		return Leaderboard{}, err
	}
	ranked := make([]domain.PlayerRating, 0, len(all))
	for _, r := range all {
		if r.Calibrated() {
			ranked = append(ranked, r)
		}
	}
	sortRatings(ranked)

	rows := make([]Row, len(ranked))
	for i, r := range ranked {
		rows[i] = Row{
			Rank: i + 1, UserID: r.UserID, Username: r.Username, Rating: r.Rating,
			Wins: r.Wins, Losses: r.Losses, Draws: r.Draws, Games: r.Games,
			Top10: i+1 <= TopHighlight,
		}
	}
	top20 := percentileCount(bandTop20Percent, len(rows))
	top60 := percentileCount(bandTop60Percent, len(rows))
	return Leaderboard{
		Season:     season,
		NumPlayers: len(rows),
		Bands: []Band{
			{Label: BandLabelTop20, Awarded: true, Players: rows[:top20]},
			{Label: BandLabelTop60, Awarded: true, Players: rows[top20:top60]},
			{Label: BandLabelParticipant, Awarded: false, Players: rows[top60:]},
		},
	}, nil
}

// ApplyInput describes one completed rated match to fold into a season. Exactly
// one side may leave UserID empty — that side is a guest (D34).
type ApplyInput struct {
	SeasonID   string
	EventID    string
	Source     string
	ExternalID string
	A, B       domain.MatchSide
	ScoreA     float64
}

// ApplyResult records one rated match and updates both players' season ratings
// (R8). Re-applying the same (source, external id) changes nothing and reports
// applied=false, so an admin-triggered Challonge sync is safe to re-run (D19).
func (s *Service) ApplyResult(ctx context.Context, in ApplyInput) (domain.MatchResult, bool, error) {
	scoreA, ok := normalizeScore(in.ScoreA)
	if !ok {
		return domain.MatchResult{}, false, domain.ErrInvalidInput
	}
	if in.A.UserID == "" && in.B.UserID == "" {
		// Two guests move nobody: there is nothing to rate.
		return domain.MatchResult{}, false, domain.ErrInvalidInput
	}
	if _, err := s.st.GetSeason(ctx, in.SeasonID); err != nil {
		return domain.MatchResult{}, false, err
	}
	if in.ExternalID != "" {
		existing, err := s.st.GetMatchByExternalID(ctx, in.Source, in.ExternalID)
		if err == nil {
			return existing, false, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return domain.MatchResult{}, false, err
		}
	}

	updated, err := s.rateSides(ctx, in, scoreA)
	if err != nil {
		return domain.MatchResult{}, false, err
	}
	match := domain.MatchResult{
		ID: id.New(), SeasonID: in.SeasonID, EventID: in.EventID,
		Source: in.Source, ExternalID: in.ExternalID,
		A: in.A, B: in.B, ScoreA: scoreA, CreatedAt: s.now().UTC(),
	}
	if err := s.st.RecordMatch(ctx, match, updated); err != nil {
		if errors.Is(err, domain.ErrMatchExists) {
			// Lost a race with a concurrent sync: the other call already scored it.
			if existing, gErr := s.st.GetMatchByExternalID(ctx, in.Source, in.ExternalID); gErr == nil {
				return existing, false, nil
			}
		}
		return domain.MatchResult{}, false, err
	}
	return match, true, nil
}

// rateSides returns the post-match rating rows for the tracked sides. A guest
// side is scored against the anchor rating and yields no row (D34).
func (s *Service) rateSides(ctx context.Context, in ApplyInput, scoreA float64) ([]domain.PlayerRating, error) {
	aTracked, bTracked := in.A.UserID != "", in.B.UserID != ""
	var aState, bState rating.State
	var err error
	if aTracked {
		if aState, err = s.stateOf(ctx, in.SeasonID, in.A.UserID); err != nil {
			return nil, err
		}
	}
	if bTracked {
		if bState, err = s.stateOf(ctx, in.SeasonID, in.B.UserID); err != nil {
			return nil, err
		}
	}
	switch {
	case aTracked && bTracked:
		na, nb := rating.ApplyPair(aState, bState, scoreA)
		return []domain.PlayerRating{s.playerRating(in.SeasonID, na), s.playerRating(in.SeasonID, nb)}, nil
	case aTracked:
		return []domain.PlayerRating{s.playerRating(in.SeasonID, rating.Apply(aState, rating.GuestRating, scoreA))}, nil
	default:
		return []domain.PlayerRating{s.playerRating(in.SeasonID, rating.Apply(bState, rating.GuestRating, 1-scoreA))}, nil
	}
}

// stateOf loads a player's season state, or a fresh one when they have not
// played yet (every season starts at the base rating, D22).
func (s *Service) stateOf(ctx context.Context, seasonID, userID string) (rating.State, error) {
	r, err := s.st.GetPlayerRating(ctx, seasonID, userID)
	if errors.Is(err, domain.ErrNotFound) {
		return rating.NewState(userID), nil
	}
	if err != nil {
		return rating.State{}, err
	}
	return rating.State{
		UserID: r.UserID, Rating: r.Rating, Games: r.Games,
		Wins: r.Wins, Losses: r.Losses, Draws: r.Draws,
	}, nil
}

func (s *Service) playerRating(seasonID string, st rating.State) domain.PlayerRating {
	return domain.PlayerRating{
		SeasonID: seasonID, UserID: st.UserID, Rating: st.Rating,
		Games: st.Games, Wins: st.Wins, Losses: st.Losses, Draws: st.Draws,
		UpdatedAt: s.now().UTC(),
	}
}

// normalizeScore accepts the three outcomes the engine scores, tolerating a
// caller that sends them as floats.
func normalizeScore(score float64) (float64, bool) {
	switch score {
	case rating.ScoreWin, rating.ScoreDraw, rating.ScoreLoss:
		return score, true
	default:
		return 0, false
	}
}

// sortRatings orders the board: most points first, then username (then id) so
// equal ratings never shuffle between requests.
func sortRatings(rs []domain.PlayerRating) {
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].Rating != rs[j].Rating {
			return rs[i].Rating > rs[j].Rating
		}
		if rs[i].Username != rs[j].Username {
			return rs[i].Username < rs[j].Username
		}
		return rs[i].UserID < rs[j].UserID
	})
}

// percentileCount returns ceil(pct% × n) — a band's cumulative boundary (D24).
// The arithmetic is integer on purpose: a float 20% can bump the ceiling by one
// (15 × 0.2 = 3.0000000000000004) and silently resize a band.
func percentileCount(pct, n int) int { return (pct*n + 99) / 100 }
