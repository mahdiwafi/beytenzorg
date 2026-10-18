// Package ratingsync folds an event's finished Challonge matches into the
// season's Rank Points (SPEC R10). Challonge stays the bracket tool and the
// source of match results; this is the one place those results cross into RP.
//
// The sync is admin-triggered and idempotent: each Challonge match is recorded
// under (source "challonge", its match id), so re-running the sync after a
// partial bracket never double-counts a game (R9.2).
package ratingsync

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// sourceChallonge tags every match this package records. Together with the
// Challonge match id it is the idempotency key (R9.2).
const sourceChallonge = "challonge"

// BracketReader is the slice of the bracket service the sync consumes: the
// event's matches already resolved to participant ids and names (R6.6).
type BracketReader interface {
	ListEventMatches(ctx context.Context, eventID string) (domain.Event, bracket.EventMatchesView, error)
}

// Rater is the slice of the standings service the sync consumes: record the
// bracket's finished matches, then rebuild the season from everything recorded
// (R9.5). Recording is a batch so a big bracket costs one store roundtrip
// rather than one per match (R10.4).
type Rater interface {
	RecordResults(ctx context.Context, in []standings.ApplyInput) (applied, already int, err error)
	Rebuild(ctx context.Context, seasonID string) (standings.RebuildReport, error)
}

// Service syncs bracket results into season RP.
type Service struct {
	st    store.Store
	src   BracketReader
	rater Rater
	logf  func(string, ...any)
}

// NewService wires a sync Service.
func NewService(st store.Store, src BracketReader, rater Rater) *Service {
	return &Service{st: st, src: src, rater: rater, logf: func(string, ...any) {}}
}

// Stats is the admin-facing summary of one sync run.
type Stats struct {
	BracketURL string `json:"bracket_url"`
	// Matches is every match on the bracket; Completed is how many are finished.
	// A bracket with an unfinished match is refused before any of this is filled
	// in (R10.1).
	Matches   int `json:"matches"`
	Completed int `json:"completed"`
	// Applied counts matches newly folded into RP; AlreadyRated counts completed
	// matches a previous run had already recorded (a re-run is a no-op).
	Applied      int `json:"applied"`
	AlreadyRated int `json:"already_rated"`
	// Draws is how many of the bracket's matches were scoreless or tied (R10.4)
	// — a no-show, not a game — and are therefore left out of RP entirely.
	// Counted on a re-run too, because it describes the bracket.
	Draws int `json:"draws"`
	// Removed is how many previously recorded matches this run deleted: a draw
	// that an older rule had rated. The season is rebuilt afterwards, so their
	// RP leaves the board (R10.4).
	Removed int `json:"removed"`
	// Skipped counts completed matches that cannot move RP for another reason:
	// a bye (one side empty), a match with no decided winner, or a
	// guest-vs-guest pairing.
	Skipped int `json:"skipped"`
	// Players is the number of distinct accounts whose RP actually moved when
	// the season was rebuilt (R10.6). A re-run of an unchanged bracket moves
	// nobody, so it reports 0 — the honest answer to "did the board change?".
	Players int `json:"players"`
	// Guests are the Challonge participants resolved to no account (D34) — they
	// are rated at the anchor and never tracked. Reported so the admin can see
	// who was not counted.
	Guests []string `json:"guests"`
}

// SyncEventResults reads the event's bracket and applies every finished match to
// the season's Rank Points, returning a summary. An event with no bracket yet
// yields an empty summary and no error. Challonge failures surface wrapped as
// domain.ErrChallonge (502) by the bracket service.
func (s *Service) SyncEventResults(ctx context.Context, eventID string) (Stats, error) {
	var stats Stats
	ev, view, err := s.src.ListEventMatches(ctx, eventID)
	if err != nil {
		return stats, err
	}
	stats.BracketURL = view.BracketURL

	regs, err := s.st.ListRegistrationsByEvent(ctx, eventID)
	if err != nil {
		return stats, err
	}
	// A registration's Challonge participant id is the only authoritative link
	// from a bracket entry to an account — it is written when the admin scans the
	// player's QR (R6). Anyone else on the bracket (added by hand) is a guest
	// (D34), so there is no name matching to get wrong.
	account := map[string]string{}
	for _, r := range regs {
		if r.ChallongeParticipantID != "" && r.UserID != "" {
			account[r.ChallongeParticipantID] = r.UserID
		}
	}

	// R10.1 — only a finished bracket may be synced. A half-played event must
	// never move the board, so this is checked before a single match is
	// recorded: nothing at all happens.
	stats.Matches = len(view.Matches)
	for _, m := range view.Matches {
		if m.State != bracket.MatchComplete {
			return stats, fmt.Errorf("%w: match %s is %s", domain.ErrBracketUnfinished, m.ID, m.State)
		}
		stats.Completed++
	}

	guests := map[string]struct{}{}
	pending := make([]standings.ApplyInput, 0, len(view.Matches))
	draws := make([]string, 0, 4)
	for _, m := range view.Matches {
		// A bye has a single side; a finished match with no winner is unusable.
		if m.Player1 == nil || m.Player2 == nil {
			stats.Skipped++
			continue
		}
		// A scoreless 0–0 or a tied match is a no-show, not a game: someone left
		// early or never came. It is left out of RP entirely (R10.4), even though
		// Challonge keeps a winner_id on a 0–0 so the bracket can advance. A
		// played match against a guest or an early leaver still counts — only the
		// scoreless result is ignored.
		if m.Draw || bracket.IsDraw(m.Scores, false) {
			stats.Draws++
			draws = append(draws, m.ID)
			continue
		}
		if m.Winner != bracket.WinnerPlayer1 && m.Winner != bracket.WinnerPlayer2 {
			stats.Skipped++
			continue
		}
		a := resolve(m.Player1, account, guests)
		b := resolve(m.Player2, account, guests)
		if a.UserID == "" && b.UserID == "" {
			stats.Skipped++ // two guests: nobody's RP could move
			continue
		}
		scoreA := rating.ScoreLoss
		if m.Winner == bracket.WinnerPlayer1 {
			scoreA = rating.ScoreWin
		}
		var playedAt time.Time
		if m.PlayedAt != nil {
			playedAt = *m.PlayedAt
		}
		// The game's round totals in player order (R8.7/D70): the replay scales
		// the swing by their margin and the history prints the score. An
		// unparseable score leaves both at zero — full K, and no score shown.
		aPoints, bPoints, _ := bracket.ScoreRounds(m.Scores)
		pending = append(pending, standings.ApplyInput{
			SeasonID: ev.SeasonID, EventID: ev.ID,
			Source: sourceChallonge, ExternalID: m.ID,
			A: a, B: b, ScoreA: scoreA, Stage: m.Stage, PlayOrder: m.PlayOrder,
			PlayedAt: playedAt, APoints: aPoints, BPoints: bPoints,
		})
	}
	// A draw an older rule recorded as a result must leave the replay too, not
	// just be skipped on this pass — otherwise its RP would survive every later
	// sync (R10.4). One statement for the whole bracket.
	stats.Removed, err = s.st.DeleteMatches(ctx, sourceChallonge, draws)
	if err != nil {
		return stats, fmt.Errorf("removing scoreless matches: %w", err)
	}
	// One store roundtrip for the whole bracket (R10.4) — a 119-match event
	// otherwise spends one per match and can outlive the request.
	applied, already, err := s.rater.RecordResults(ctx, pending)
	if err != nil {
		return stats, fmt.Errorf("recording bracket results: %w", err)
	}
	stats.Applied, stats.AlreadyRated = applied, already

	// R10.5 — the recording changed nothing anybody can see until the season is
	// rebuilt, and the rebuild is the only thing that moves the board. It runs
	// after every successful pass, so a season whose stored ±RP went missing is
	// healed by the next sync.
	report, err := s.rater.Rebuild(ctx, ev.SeasonID)
	if err != nil {
		return stats, fmt.Errorf("rebuilding season %s: %w", ev.SeasonID, err)
	}
	stats.Players = len(report.Moved)
	stats.Guests = sortedKeys(guests)
	return stats, nil
}

// resolve maps a bracket side to an account, or marks it a guest (D34).
func resolve(p *bracket.MatchPlayer, account map[string]string, guests map[string]struct{}) domain.MatchSide {
	ms := domain.MatchSide{Name: p.Name}
	uid, ok := account[p.ID]
	if !ok {
		guests[p.Name] = struct{}{}
		return ms
	}
	ms.UserID = uid
	return ms
}

func sortedKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
