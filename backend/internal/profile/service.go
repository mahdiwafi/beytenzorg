// Package profile implements a player's identity card (SPEC R11): the summary
// behind the profile page, the match history under it, and the avatar image.
//
// It owns no numbers of its own. The rank, the band and the RP come from the
// standings board, the ±RP comes from the match row the rebuild wrote, and the
// avatar is validated with the same rule a deck photo is (internal/media) — so
// a profile can never disagree with the board it belongs to.
package profile

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/media"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// Board is the slice of the standings service a profile needs: the season's
// ranked board, which is what turns a rating into a rank and a band.
type Board interface {
	Leaderboard(ctx context.Context, seasonID string) (standings.Leaderboard, error)
}

// Service contains the R11 use-cases.
type Service struct {
	st    store.Store
	board Board
}

// NewService wires a profile Service.
func NewService(st store.Store, board Board) *Service {
	return &Service{st: st, board: board}
}

// Result is a player's own outcome in one match, as the profile shows it.
type Result string

const (
	ResultWin  Result = "win"
	ResultLoss Result = "loss"
	ResultDraw Result = "draw"
)

// Profile is one player's identity card (R11.1).
type Profile struct {
	UserID   string
	Username string
	// AvatarPath is where the avatar is served, or "" when there is none and the
	// client draws its placeholder (R11.3).
	AvatarPath string
	Season     domain.Season

	// RatingVisible is true once the player may see their own RP (five rated
	// games). Before that the card shows GamesToRating instead (R11.1/D72).
	RatingVisible bool
	// Calibrated is true once the player is ranked (fifteen rated games). Until
	// then there is no rank or band, but the RP is still shown when visible.
	Calibrated bool
	// Provisional is the window between the two: RP visible, not ranked.
	Provisional bool
	Rating      float64
	Rank        int
	Band        string
	// GamesToRating is how many rated games remain before RP appears, and
	// GamesNeeded how many remain before the player is ranked (D72).
	GamesToRating int
	GamesNeeded   int

	Games      int
	Wins       int
	Losses     int
	Draws      int
	WinPercent int
}

// Profile assembles one player's card. An unknown player is ErrNotFound, and an
// unknown season surfaces from the board. Rank, band and RP are read off the
// board rather than recomputed, so the profile and the leaderboard agree by
// construction.
func (s *Service) Profile(ctx context.Context, seasonID, userID string) (Profile, error) {
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	hasAvatar, err := s.st.HasUserAvatar(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	board, err := s.board.Leaderboard(ctx, seasonID)
	if err != nil {
		return Profile{}, err
	}

	p := Profile{
		UserID: userID, Username: u.Username,
		AvatarPath: standings.AvatarPath(userID, hasAvatar),
		Season:     board.Season,
	}
	r, err := s.st.GetPlayerRating(ctx, seasonID, userID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return Profile{}, err
	}
	if err == nil {
		p.Games, p.Wins, p.Losses, p.Draws = r.Games, r.Wins, r.Losses, r.Draws
		p.RatingVisible = r.RatingVisible()
		p.Calibrated = r.Calibrated()
		p.Provisional = r.Provisional()
		// Five rated games earn the number, even though rank and band wait for
		// the calibration gate (D25/D72).
		if p.RatingVisible {
			p.Rating = r.Rating
		}
	}
	if p.Games > 0 {
		p.WinPercent = int(math.Round(100 * float64(p.Wins) / float64(p.Games)))
	}
	if !p.Calibrated {
		p.GamesNeeded = rating.CalibrationGames - p.Games
		if !p.RatingVisible {
			p.GamesToRating = rating.RatingVisibleGames - p.Games
		}
		return p, nil
	}
	if row, band, ok := ranked(board, userID); ok {
		p.Rating, p.Rank, p.Band = row.Rating, row.Rank, band
	}
	return p, nil
}

// ranked looks a player up on the board. A calibrated player is always there
// (D25), so this is also what says a profile's numbers are trustworthy.
func ranked(board standings.Leaderboard, userID string) (standings.Row, string, bool) {
	for _, band := range board.Bands {
		for _, row := range band.Players {
			if row.UserID == userID {
				return row, band.Label, true
			}
		}
	}
	return standings.Row{}, "", false
}

// HistoryEntry is one line of a player's match history (R11.2).
type HistoryEntry struct {
	MatchID string
	// Opponent is the other side as the page should name them: a tracked
	// opponent's current username, or — for a guest (D34) — the bracket name
	// they were entered under, which is all anyone knows about them.
	Opponent       string
	OpponentUserID string
	Result         Result
	// RPDelta is the ±RP this match moved the player, as stored when the match
	// was recorded; nil when the match predates that (R11.2).
	RPDelta *int
	// Stage is which half of the event the match belongs to: the group stage or
	// the top cut (R10.2). It is a sort key before PlayOrder because Challonge
	// restarts play order at each stage. The client labels the row with it.
	Stage string
	// PlayOrder is the bracket's own ordering of this match (R10.2). It is the
	// history's fallback sort key inside a stage for a row with no recorded
	// time, so the list still reads in the order the rebuild folded the event.
	PlayOrder int64
	// PlayedAt is when the bracket recorded the result (Challonge's
	// timestamps.updated_at) — the timestamp the page prints, and the key that
	// orders a stage's rows the same way the rebuild graded them (R11.2). Zero
	// when the source reported none.
	PlayedAt time.Time
	// PointsFor and PointsAgainst are the round totals from this player's side
	// (R11.2): a 4–3 win is 4 and 3, and the same match reads 3 and 4 on the
	// opponent's page. Both zero when the match carries no usable score.
	PointsFor, PointsAgainst int
	EventID                  string
	EventName                string
	// Date is the event's date — the day the match was actually played — not
	// the moment an admin pressed sync. A match whose event is gone falls back
	// to the only timestamp it still carries.
	Date time.Time
}

// History returns a player's rated matches, newest first. A match the player was
// not in is not theirs, and a match against a guest still counts (R11.2).
func (s *Service) History(ctx context.Context, seasonID, userID string) ([]HistoryEntry, error) {
	if _, err := s.st.GetUserByID(ctx, userID); err != nil {
		return nil, err
	}
	if _, err := s.st.GetSeason(ctx, seasonID); err != nil {
		return nil, err
	}
	matches, err := s.st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		return nil, err
	}
	names := newNamer(s.st)
	out := []HistoryEntry{}
	for _, m := range matches {
		e, ok := names.entry(ctx, m, userID)
		if !ok {
			continue
		}
		out = append(out, e)
	}
	// Newest first, in the order the season was graded (D57): events by their
	// own date, latest first; inside one event the top cut before the group
	// stage; inside a stage the recorded time descending — the last match
	// played first, exactly as the rebuild folded it — falling back to play
	// order descending for rows with no timestamp, then the fold's own id
	// tie-break. Stage must come before either because each stage's play order
	// restarts at 1, which otherwise buried a top-cut final in the middle of
	// the group stage. The event id keeps two events on the same day together,
	// in the fold's same-day order reversed, so one tournament's rows never
	// interleave with another's.
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		if out[i].EventID != out[j].EventID {
			return out[i].EventID > out[j].EventID
		}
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
		return out[i].MatchID < out[j].MatchID
	})
	return out, nil
}

// namer resolves the names a history needs — one account, one event — at most
// once per read. A name that cannot be resolved stays empty rather than failing
// the whole page.
type namer struct {
	st     store.Store
	users  map[string]string
	events map[string]domain.Event
}

func newNamer(st store.Store) *namer {
	return &namer{st: st, users: map[string]string{}, events: map[string]domain.Event{}}
}

// entry renders one match from userID's side, or reports false when the player
// was not in it.
func (n *namer) entry(ctx context.Context, m domain.MatchResult, userID string) (HistoryEntry, bool) {
	var opponent domain.MatchSide
	var delta *int
	var score float64
	var pointsFor, pointsAgainst int
	switch {
	case m.A.UserID == userID:
		opponent, delta, score = m.B, m.ARPDelta, m.ScoreA
		pointsFor, pointsAgainst = m.APoints, m.BPoints
	case m.B.UserID == userID:
		opponent, delta, score = m.A, m.BRPDelta, 1-m.ScoreA
		pointsFor, pointsAgainst = m.BPoints, m.APoints
	default:
		return HistoryEntry{}, false
	}
	ev := n.event(ctx, m.EventID)
	date := ev.Date
	if date.IsZero() {
		date = m.CreatedAt // an orphaned match keeps the only time it has
	}
	e := HistoryEntry{
		MatchID: m.ID, OpponentUserID: opponent.UserID, RPDelta: delta,
		Result:    resultOf(score),
		Stage:     m.Stage,
		PlayOrder: m.PlayOrder,
		PlayedAt:  m.PlayedAt,
		PointsFor: pointsFor, PointsAgainst: pointsAgainst,
		EventID:   m.EventID,
		EventName: ev.Name,
		Date:      date,
	}
	if opponent.UserID != "" {
		e.Opponent = n.username(ctx, opponent.UserID)
	}
	if e.Opponent == "" {
		e.Opponent = opponent.Name // a guest's bracket name is the only name there is
	}
	return e, true
}

func (n *namer) username(ctx context.Context, userID string) string {
	if name, ok := n.users[userID]; ok {
		return name
	}
	name := ""
	if u, err := n.st.GetUserByID(ctx, userID); err == nil {
		name = u.Username
	}
	n.users[userID] = name
	return name
}

func (n *namer) event(ctx context.Context, eventID string) domain.Event {
	if eventID == "" {
		return domain.Event{}
	}
	if ev, ok := n.events[eventID]; ok {
		return ev
	}
	var ev domain.Event
	if got, err := n.st.GetEvent(ctx, eventID); err == nil {
		ev = got
	}
	n.events[eventID] = ev
	return ev
}

// resultOf reads a score from the player's own side of the match.
func resultOf(score float64) Result {
	switch {
	case score > rating.ScoreDraw:
		return ResultWin
	case score < rating.ScoreDraw:
		return ResultLoss
	default:
		return ResultDraw
	}
}

// SetAvatar stores a player's avatar, replacing any previous one (R11.3). The
// image is held to the same rule as a deck photo, and a rejected upload leaves
// the previous avatar untouched.
func (s *Service) SetAvatar(ctx context.Context, userID string, photo []byte) error {
	if _, err := s.st.GetUserByID(ctx, userID); err != nil {
		return err
	}
	ct, err := media.SniffImage(photo)
	if err != nil {
		return err
	}
	return s.st.SetUserAvatar(ctx, userID, photo, ct)
}

// Avatar returns an avatar's bytes to the API's signed-in caller (R11.3/D75):
// the board is public but the image is not, so the handler is behind auth and a
// signed-out visitor sees initials instead. A player who has never uploaded one
// has none — ErrNotFound, which the API serves as 404 and the client answers
// with its placeholder.
func (s *Service) Avatar(ctx context.Context, userID string) ([]byte, string, error) {
	return s.st.UserAvatar(ctx, userID)
}
