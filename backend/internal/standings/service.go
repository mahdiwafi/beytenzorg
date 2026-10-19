// Package standings implements the season leaderboard (SPEC §5, R9):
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
	// AvatarPath is where this player's avatar is served, or "" when they have
	// none — the client then draws its own placeholder (R9.3/R11.3).
	AvatarPath string
	Top10      bool

	// The two-gate state (D72). Rating is only serialized when RatingVisible is
	// true, so a sub-five-game row never leaks its number. A provisional row may
	// carry a rank in the Everyone view, but never in the official bands (D74).
	RatingVisible bool
	Provisional   bool
	// GamesToRating is how many rated games remain before the RP appears, and
	// GamesNeeded how many remain before the player is ranked.
	GamesToRating int
	GamesNeeded   int
}

// AvatarPath is a player's login-only image path (R11.3/D75): the board row
// carries it, but a signed-out visitor draws initials and only a signed-in
// client fetches it. It is a path, not an absolute URL: the same host serves
// the app and the API.
func AvatarPath(userID string, hasAvatar bool) string {
	if !hasAvatar {
		return ""
	}
	return "/api/users/" + userID + "/avatar"
}

// Band is one percentile group of the leaderboard.
type Band struct {
	Label   string
	Awarded bool
	Players []Row
}

// Everyone is the inclusive leaderboard view (D74): calibrated and provisional
// players ranked together by RP, so a provisional player can see how they place
// against the whole field. Calibrating holds the players under five games, whose
// RP is still hidden — they cannot be placed, so they stay unranked.
type Everyone struct {
	NumPlayers  int
	Bands       []Band
	Calibrating []Row
}

// Leaderboard is a season's standings in its two views (D74). NumPlayers/Bands
// are the official board: calibrated players only, and the pool the percentile
// bands are computed over (D25). Everyone adds provisional players to that
// ranking for placement, marked as such.
type Leaderboard struct {
	Season     domain.Season
	NumPlayers int
	Bands      []Band
	Everyone   Everyone
}

// Leaderboard ranks a season's calibrated players, and separately ranks the
// calibrated + provisional players together for the Everyone view. Players
// under five games appear only in Everyone.Calibrating, with the RP withheld
// (D25/D72/D74).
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
	provisional := make([]domain.PlayerRating, 0, len(all))
	hidden := make([]domain.PlayerRating, 0, len(all))
	for _, r := range all {
		switch {
		case r.Calibrated():
			ranked = append(ranked, r)
		case r.RatingVisible():
			provisional = append(provisional, r)
		default:
			hidden = append(hidden, r)
		}
	}

	// The Everyone pool is every player whose RP is visible, in one ranking.
	everyone := make([]domain.PlayerRating, 0, len(ranked)+len(provisional))
	everyone = append(everyone, ranked...)
	everyone = append(everyone, provisional...)

	return Leaderboard{
		Season:     season,
		NumPlayers: len(ranked),
		Bands:      buildBands(ranked),
		Everyone: Everyone{
			NumPlayers:  len(everyone),
			Bands:       buildBands(everyone),
			Calibrating: waitingRows(hidden),
		},
	}, nil
}

// buildBands sorts a pool by RP and splits it into the three percentile bands.
// Both views go through it, so a placement rank and an official rank cannot
// disagree about tie-breaking or band sizing. The pool is mutated in place.
func buildBands(rs []domain.PlayerRating) []Band {
	sortRatings(rs)
	rows := make([]Row, len(rs))
	for i, r := range rs {
		rows[i] = rowFrom(r, i+1)
	}
	top20 := percentileCount(bandTop20Percent, len(rows))
	top60 := percentileCount(bandTop60Percent, len(rows))
	return []Band{
		{Label: BandLabelTop20, Awarded: true, Players: rows[:top20]},
		{Label: BandLabelTop60, Awarded: true, Players: rows[top20:top60]},
		{Label: BandLabelParticipant, Awarded: false, Players: rows[top60:]},
	}
}

// rowFrom is one player's line. Rank is the position in whichever pool built
// the row: official for Bands, combined placement for Everyone.Bands, and 0 for
// the unranked Calibrating list.
func rowFrom(r domain.PlayerRating, rank int) Row {
	return Row{
		Rank: rank, UserID: r.UserID, Username: r.Username, Rating: r.Rating,
		Wins: r.Wins, Losses: r.Losses, Draws: r.Draws, Games: r.Games,
		AvatarPath:    AvatarPath(r.UserID, r.HasAvatar),
		Top10:         rank > 0 && rank <= TopHighlight,
		RatingVisible: r.RatingVisible(),
		Provisional:   r.Provisional(),
		GamesToRating: max(0, rating.RatingVisibleGames-r.Games),
		GamesNeeded:   max(0, rating.CalibrationGames-r.Games),
	}
}

// waitingRows lists the still-hidden players under the Everyone view, ordered
// by games played. None of them gets a rank.
func waitingRows(rs []domain.PlayerRating) []Row {
	sortCalibrating(rs)
	rows := make([]Row, len(rs))
	for i, r := range rs {
		rows[i] = rowFrom(r, 0)
	}
	return rows
}

// ApplyInput describes one completed rated match to record. Exactly one side
// may leave UserID empty — that side is a guest (D34).
type ApplyInput struct {
	SeasonID   string
	EventID    string
	Source     string
	ExternalID string
	A, B       domain.MatchSide
	ScoreA     float64
	// Stage is which half of the event the match belongs to — the group stage
	// or the top cut (R10.2). The rebuild folds the top cut first; each stage's
	// play order restarts at 1, so Stage must be compared before PlayOrder.
	Stage string
	// PlayOrder is the bracket's own ordering of this match (R10.2). The
	// rebuild folds an event's matches stage by stage, newest first (D57).
	PlayOrder int64
	// PlayedAt is when the bracket recorded the result (R9.5/R11.2). Inside a
	// stage it is the first sort key, so the replay follows the real order the
	// matches were finished; zero when the source reports no timestamp, and the
	// fold then falls back to PlayOrder.
	PlayedAt time.Time
	// APoints and BPoints are each side's round total in player order (R8.7/
	// D70). The fold scales the game's swing by their difference and the
	// history prints the score; 0/0 means the source reported no usable score
	// and the game moves the full K.
	APoints, BPoints int
}

// RecordResult records one finished rated match (R9.1/R9.2). It changes no
// ratings: the season's ratings are a cache derived from the matches by Rebuild
// (R9.5/D59), so recording and rating are two steps and only the second can
// move the board.
//
// Re-recording the same (source, external id) never counts the result twice and
// reports applied=false, which is what makes an admin-triggered Challonge sync
// safe to re-run (D19). Its stage and play order are refreshed from the bracket
// on the way through, so a re-sync also heals rows recorded before those were
// stored (D57).
func (s *Service) RecordResult(ctx context.Context, in ApplyInput) (domain.MatchResult, bool, error) {
	scoreA, ok := normalizeScore(in.ScoreA)
	if !ok {
		return domain.MatchResult{}, false, domain.ErrInvalidInput
	}
	if in.A.UserID == "" && in.B.UserID == "" {
		// Two guests move nobody: there is nothing to record.
		return domain.MatchResult{}, false, domain.ErrInvalidInput
	}
	if _, err := s.st.GetSeason(ctx, in.SeasonID); err != nil {
		return domain.MatchResult{}, false, err
	}
	if in.ExternalID != "" {
		existing, err := s.st.GetMatchByExternalID(ctx, in.Source, in.ExternalID)
		if err == nil {
			// The result is already counted and stays untouched, but the
			// bracket is still the source of truth for where the match sits in
			// the event. A re-sync refreshes the stage and play order, which is
			// how rows recorded before the stage was stored get healed (D57).
			if existing.Stage != in.Stage || existing.PlayOrder != in.PlayOrder ||
				!existing.PlayedAt.Equal(in.PlayedAt) ||
				existing.APoints != in.APoints || existing.BPoints != in.BPoints {
				if err := s.st.UpdateMatchOrdering(ctx, existing.ID, in.Stage, in.PlayOrder, in.PlayedAt, in.APoints, in.BPoints); err != nil {
					return domain.MatchResult{}, false, err
				}
				existing.Stage, existing.PlayOrder, existing.PlayedAt = in.Stage, in.PlayOrder, in.PlayedAt
				existing.APoints, existing.BPoints = in.APoints, in.BPoints
			}
			return existing, false, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return domain.MatchResult{}, false, err
		}
	}

	match := domain.MatchResult{
		ID: id.New(), SeasonID: in.SeasonID, EventID: in.EventID,
		Source: in.Source, ExternalID: in.ExternalID,
		A: in.A, B: in.B, ScoreA: scoreA,
		Stage: in.Stage, PlayOrder: in.PlayOrder, PlayedAt: in.PlayedAt,
		APoints: in.APoints, BPoints: in.BPoints, CreatedAt: s.now().UTC(),
	}
	if err := s.st.RecordMatch(ctx, match); err != nil {
		if errors.Is(err, domain.ErrMatchExists) {
			// Lost a race with a concurrent sync: the other call already has it.
			if existing, gErr := s.st.GetMatchByExternalID(ctx, in.Source, in.ExternalID); gErr == nil {
				return existing, false, nil
			}
		}
		return domain.MatchResult{}, false, err
	}
	return match, true, nil
}

// RecordResults records a whole sync's finished matches in one store call
// (R10.4). It is the batch form of RecordResult: the same rules — a score the
// engine can fold, at least one tracked side, an external id that is never
// counted twice, and the bracket-owned score, stage and play order refreshed on
// the way through (R10.2/R10.4) —
// but with one season check and one roundtrip for the whole bracket. The
// returned counts are how many rows were new and how many a previous sync had
// already recorded.
func (s *Service) RecordResults(ctx context.Context, ins []ApplyInput) (applied, already int, err error) {
	if len(ins) == 0 {
		return 0, 0, nil
	}
	// One check for the whole batch: the insert would fail on a missing season
	// anyway, but this keeps the error the same as RecordResult's.
	if _, err := s.st.GetSeason(ctx, ins[0].SeasonID); err != nil {
		return 0, 0, err
	}
	matches := make([]domain.MatchResult, 0, len(ins))
	for _, in := range ins {
		scoreA, ok := normalizeScore(in.ScoreA)
		if !ok {
			return 0, 0, domain.ErrInvalidInput
		}
		if in.A.UserID == "" && in.B.UserID == "" {
			// Two guests move nobody: there is nothing to record.
			return 0, 0, domain.ErrInvalidInput
		}
		matches = append(matches, domain.MatchResult{
			ID: id.New(), SeasonID: in.SeasonID, EventID: in.EventID,
			Source: in.Source, ExternalID: in.ExternalID,
			A: in.A, B: in.B, ScoreA: scoreA,
			Stage: in.Stage, PlayOrder: in.PlayOrder, PlayedAt: in.PlayedAt,
			APoints: in.APoints, BPoints: in.BPoints, CreatedAt: s.now().UTC(),
		})
	}
	applied, err = s.st.RecordMatches(ctx, matches)
	if err != nil {
		return 0, 0, err
	}
	return applied, len(matches) - applied, nil
}

// RebuildReport is what one Rebuild did (R9.5) — enough for the admin's sync
// banner to say whether the board actually moved (R10.5/R10.6).
type RebuildReport struct {
	SeasonID string
	// Players is how many rating rows the season holds afterwards, Matches how
	// many stored matches were folded.
	Players int
	Matches int
	// Moved are the accounts whose displayed RP this rebuild changed. Empty when
	// the rebuild reproduced the board exactly — a re-sync of a finished bracket
	// (R10.5).
	Moved []string
}

// Rebuild recomputes a season's Rank Points from its stored matches alone
// (R9.5/D59): the season's events in date order, each event's top cut replayed
// before its group stage and each stage in DESCENDING play order — the final
// first, the first group round last (D57) — every player starting from the base
// rating at a constant K. It then rewrites
// player_ratings wholesale and stamps each match's ±RP, which is what the
// profile history reads instead of replaying (R11.2).
//
// It is deterministic: no clock, no randomness, no dependence on the order
// results arrived in — so re-running it is always safe, and it is the only
// thing that moves the board.
func (s *Service) Rebuild(ctx context.Context, seasonID string) (RebuildReport, error) {
	report := RebuildReport{SeasonID: seasonID}
	if _, err := s.st.GetSeason(ctx, seasonID); err != nil {
		return report, err
	}
	before, err := s.st.ListSeasonRatings(ctx, seasonID)
	if err != nil {
		return report, err
	}
	events, err := s.st.ListEventsBySeason(ctx, seasonID)
	if err != nil {
		return report, err
	}
	matches, err := s.st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		return report, err
	}
	report.Matches = len(matches)

	byEvent := map[string][]domain.MatchResult{}
	for _, m := range matches {
		byEvent[m.EventID] = append(byEvent[m.EventID], m)
	}

	states := map[string]rating.State{}
	deltas := make([]domain.MatchDelta, 0, len(matches))
	for _, ev := range events {
		for _, m := range newestFirst(byEvent[ev.ID]) {
			deltas = append(deltas, fold(states, m))
		}
		delete(byEvent, ev.ID)
	}
	// A match whose event is not one of the season's (a stale row, or one
	// written by hand) is still rated — it is folded last, in a fixed order, so
	// nothing a player can see silently disappears from the arithmetic.
	for _, orphans := range sortedOrphanEvents(byEvent) {
		for _, m := range newestFirst(orphans) {
			deltas = append(deltas, fold(states, m))
		}
	}

	rows := make([]domain.PlayerRating, 0, len(states))
	for _, st := range states {
		rows = append(rows, s.playerRating(seasonID, st))
	}
	// A deterministic write order, so two rebuilds of the same season touch the
	// store identically.
	sort.Slice(rows, func(i, j int) bool { return rows[i].UserID < rows[j].UserID })

	if err := s.st.ReplaceSeasonRatings(ctx, seasonID, rows); err != nil {
		return report, err
	}
	if err := s.st.SetMatchRPDeltas(ctx, deltas); err != nil {
		return report, err
	}

	report.Players = len(rows)
	report.Moved = movedPlayers(before, rows)
	return report, nil
}

// fold plays one stored match into the season's running states and returns the
// ±RP to stamp on it. Each side is scored against the other's pre-match rating
// (R8.5); a guest side (D34) is scored against the anchor and is never tracked,
// so it yields no delta and no rating row.
func fold(states map[string]rating.State, m domain.MatchResult) domain.MatchDelta {
	delta := domain.MatchDelta{MatchID: m.ID}
	// How decisive the win was (R8.7/D70). One coefficient for the whole game,
	// so a match stays zero-sum; a row with no usable score moves the full K.
	margin := m.APoints - m.BPoints
	if margin < 0 {
		margin = -margin
	}
	c := rating.MarginCoefficient(margin)
	aTracked, bTracked := m.A.UserID != "", m.B.UserID != ""
	switch {
	case aTracked && bTracked:
		a, b := stateFor(states, m.A.UserID), stateFor(states, m.B.UserID)
		na, nb := rating.ApplyPairWeighted(a, b, m.ScoreA, c)
		states[m.A.UserID], states[m.B.UserID] = na, nb
		delta.A = shifted(a, na)
		delta.B = shifted(b, nb)
	case aTracked:
		a := stateFor(states, m.A.UserID)
		na := rating.ApplyWeighted(a, rating.GuestRating, m.ScoreA, c)
		states[m.A.UserID] = na
		delta.A = shifted(a, na)
	default:
		b := stateFor(states, m.B.UserID)
		nb := rating.ApplyWeighted(b, rating.GuestRating, 1-m.ScoreA, c)
		states[m.B.UserID] = nb
		delta.B = shifted(b, nb)
	}
	return delta
}

// shifted is the ±RP a side moved, as the player sees it: the difference of the
// two ROUNDED ratings, so the numbers a history prints telescope into the RP
// above them (AC-R11.2).
func shifted(before, after rating.State) *int {
	d := rating.DisplayRating(after.Rating) - rating.DisplayRating(before.Rating)
	return &d
}

// stateFor returns a player's running state, or a fresh season-opening one when
// they have not played yet — every season starts at the base rating (D22).
func stateFor(states map[string]rating.State, userID string) rating.State {
	if st, ok := states[userID]; ok {
		return st
	}
	return rating.NewState(userID)
}

// newestFirst orders one event's matches the way the replay folds them: the
// top cut before the group stage, and inside a stage the latest recorded match
// first (D57). Stage must come first because Challonge restarts
// suggested_play_order at each stage — a top cut final can carry play order 3
// while the group stage still has play orders in the twenties. The bracket's
// recorded time is the finest key the source gives us, so it orders matches
// finished out of suggested order; play order remains the fallback for rows
// with no timestamp. Ties break on the match id so a rebuild is reproducible.
func newestFirst(ms []domain.MatchResult) []domain.MatchResult {
	out := make([]domain.MatchResult, len(ms))
	copy(out, ms)
	sort.Slice(out, func(i, j int) bool {
		si, sj := domain.StageRank(out[i].Stage), domain.StageRank(out[j].Stage)
		if si != sj {
			return si > sj
		}
		if c, ok := domain.ComparePlayedAt(out[i].PlayedAt, out[j].PlayedAt); ok {
			return c > 0
		}
		if out[i].PlayOrder != out[j].PlayOrder {
			return out[i].PlayOrder > out[j].PlayOrder
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// sortedOrphanEvents flattens the matches of events the season does not own,
// ordered by event id, so they are folded in a fixed order too.
func sortedOrphanEvents(byEvent map[string][]domain.MatchResult) [][]domain.MatchResult {
	ids := make([]string, 0, len(byEvent))
	for id := range byEvent {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([][]domain.MatchResult, 0, len(ids))
	for _, id := range ids {
		out = append(out, byEvent[id])
	}
	return out
}

// movedPlayers names the accounts whose displayed RP a rebuild changed. A
// rebuild that reproduces the board reports nobody (R10.5).
func movedPlayers(before, after []domain.PlayerRating) []string {
	was := make(map[string]int, len(before))
	for _, r := range before {
		was[r.UserID] = rating.DisplayRating(r.Rating)
	}
	now := make(map[string]struct{}, len(after))
	for _, r := range after {
		now[r.UserID] = struct{}{}
	}
	moved := []string{}
	for _, r := range after {
		if prev, ok := was[r.UserID]; !ok || prev != rating.DisplayRating(r.Rating) {
			moved = append(moved, r.UserID)
		}
	}
	for _, r := range before {
		if _, ok := now[r.UserID]; !ok {
			moved = append(moved, r.UserID) // a player who left the board
		}
	}
	sort.Strings(moved)
	return moved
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

// sortCalibrating orders the unranked list: players whose RP is visible first,
// then by games played, with the same stable tie-breaking as sortRatings. In
// the Everyone view the list holds only still-hidden players, so the games
// order is what matters (D74).
func sortCalibrating(rs []domain.PlayerRating) {
	sort.SliceStable(rs, func(i, j int) bool {
		vi, vj := rs[i].RatingVisible(), rs[j].RatingVisible()
		if vi != vj {
			return vi
		}
		if vi && rs[i].Rating != rs[j].Rating {
			return rs[i].Rating > rs[j].Rating
		}
		if rs[i].Games != rs[j].Games {
			return rs[i].Games > rs[j].Games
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
