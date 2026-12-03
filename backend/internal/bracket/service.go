// Package bracket implements SPEC R6 — adding verified participants to the
// event's Challonge bracket and reading its results back.
//
// The bracket is one the **admin built in the club's community** on Challonge
// and linked to the event by URL (D56): the app never creates, renames or
// deletes a tournament, and an event with no link simply has no bracket yet.
// The shape the club runs is a two-stage one — a group stage (round robin or
// Swiss) feeding a double-elimination top cut — which is what the participant
// list's group ids and the stage split of the match list assume. Challonge
// stays the bracket tool and the source of truth for brackets (SPEC D4/D5),
// including which group-stage format was played: the app reads that format
// rather than assuming every group is a round robin (D106).
package bracket

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// Tournament is the subset of a Challonge tournament we persist.
type Tournament struct {
	ID  string // Challonge tournament id
	URL string // full user-facing bracket URL
	// GroupStage describes the group half of a two-stage tournament. It is nil
	// for a single-stage bracket (or an older payload that does not report it).
	GroupStage *GroupStage
}

// GroupStage is the bracket's own description of its group half. The match
// list is one flat endpoint with no stage id, so the app needs the format to
// know where the group stage ends and the top cut begins (D106). Swiss and
// round-robin groups produce different match counts for the same roster.
type GroupStage struct {
	StageType    string // Challonge's group_stage_options.stage_type, e.g. "swiss"
	SwissRounds  int    // number of Swiss rounds (swiss only)
	RRIterations int    // round-robin iterations (round robin only; 0 means once)
}

// AddParticipantInput identifies a player for the bracket. SPEC R6.1/D56: the
// player is pushed in as their **app username** — the only name the app knows.
// No Challonge username is collected anywhere, and no email is sent (v2.1 would
// turn it into a pending invitation instead of an active participant).
type AddParticipantInput struct {
	Name string
}

// Participant is one player on the bracket (R6.6 match listing).
type Participant struct {
	ID      int64
	Name    string
	GroupID *int64 // set during the group stage; identifies which group they were in
}

// Match is a raw Challonge match as the adapter returns it (R6.6). Both stage
// types come back through the same flat endpoint, so players are resolved from
// the player1/player2 relationships when present and from
// points_by_participant otherwise (completed double-elimination matches only
// expose the latter).
type Match struct {
	ID         string
	Round      int
	Identifier string
	State      string
	Scores     string
	// PlayOrder is Challonge's own suggested_play_order — the order the bracket
	// expects these matches to be played in, which is what makes the RP replay
	// reproducible from the stored results (R10.2). Zero when the API does not
	// report one.
	PlayOrder int64
	// PlayedAt is when Challonge last recorded the result
	// (timestamps.updated_at). It orders the replay and the history by when a
	// match was actually finished, inside its stage (R9.5/R11.2).
	PlayedAt *time.Time
	// Tie is Challonge's own draw flag. A round-robin game may be scored as a
	// draw (no winner), which the sync leaves unrated (R10.4).
	Tie       bool
	Player1ID *int64
	Player2ID *int64
	WinnerID  *int64
}

// API is the Challonge boundary. Implementations: a real HTTP v2.1 client
// authenticated with the account's classic API key (CHALLONGE_API_KEY via the
// documented Authorization-Type: v1 headers — challonge.go) or a test double.
type API interface {
	// ResolveTournament looks up the bracket the admin linked to the event, by
	// its Challonge id or url slug, inside the club's community (D56).
	ResolveTournament(ctx context.Context, idOrSlug string) (Tournament, error)
	// AddParticipant adds a player and returns the Challonge participant id.
	AddParticipant(ctx context.Context, tournamentID string, in AddParticipantInput) (int64, error)
	// UpdateParticipant renames an existing participant. The app uses it to
	// take the "(OTW)" marker off a player who was marked Arriving Late and has
	// now been verified at the desk.
	UpdateParticipant(ctx context.Context, tournamentID string, participantID int64, name string) error
	// ListParticipants lists every participant (name + RR group) on the bracket.
	ListParticipants(ctx context.Context, tournamentID string) ([]Participant, error)
	// ListMatches lists every match on the bracket — both stages. Implementations
	// must page until they have all of them (R6.6 exists because a partial pull
	// silently under-counts matches).
	ListMatches(ctx context.Context, tournamentID string) ([]Match, error)
}

// Service contains the R6 add-to-bracket use-cases.
type Service struct {
	st   store.Store
	api  API
	logf func(format string, args ...any)
	now  func() time.Time
}

// Option customizes the Service (tests inject a fake API).
type Option func(*Service)

// WithAPI installs a Challonge adapter (default: env-configured HTTP client).
func WithAPI(a API) Option { return func(sv *Service) { sv.api = a } }

// WithLogf overrides the logger (tests keep output quiet).
func WithLogf(l func(format string, args ...any)) Option { return func(sv *Service) { sv.logf = l } }

// WithNow pins the clock (tests).
func WithNow(n func() time.Time) Option { return func(sv *Service) { sv.now = n } }

// NewService wires the R6 Service. Without a Challonge api key
// (CHALLONGE_API_KEY) or a community (CHALLONGE_COMMUNITY) the real adapter
// returns a clear domain.ErrChallonge so registrations stay retryable (R6.3).
func NewService(st store.Store, opts ...Option) *Service {
	sv := &Service{
		st: st, api: newHTTPAPI(), logf: log.Printf, now: time.Now,
	}
	for _, o := range opts {
		o(sv)
	}
	return sv
}

// AddToBracket adds a verified registration to its event's Challonge bracket by
// the player's app username (AC-R6.1). The bracket is the one the admin linked
// (R6.2): an event with no link is ErrNoBracket, and nothing is created. Every
// Challonge failure is surfaced as a wrapped domain.ErrChallonge and the
// registration stays `confirmed`, so the admin can retry (AC-R6.3).
func (s *Service) AddToBracket(ctx context.Context, regID string) (domain.Registration, error) {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.Registration{}, err
	}
	switch reg.Status {
	case domain.RegStatusAddedToBracket:
		return domain.Registration{}, domain.ErrAlreadyInBracket
	case domain.RegStatusConfirmed:
	default:
		return domain.Registration{}, domain.ErrNotConfirmed
	}

	ev, err := s.st.GetEvent(ctx, reg.EventID)
	if err != nil {
		return domain.Registration{}, err
	}
	user, err := s.st.GetUserByID(ctx, reg.UserID)
	if err != nil {
		return domain.Registration{}, err
	}
	ev, err = s.resolveBracket(ctx, ev)
	if err != nil {
		return domain.Registration{}, err
	}

	name := bracketName(user.Username, reg.CheckinMark)
	pid, existing, err := s.addOrAdoptParticipant(ctx, ev.ChallongeTournamentID, name)
	if err != nil {
		return domain.Registration{}, wrapChallonge(fmt.Sprintf("adding %s to bracket", name), err)
	}
	// The Challonge round trip is the widest window in the app. Re-read the row
	// before writing it, so a desk press that upgraded the mark meanwhile is not
	// reverted by this stale copy (R5.12) — and guard the status for the same
	// reason.
	fresh, err := s.st.GetRegistrationByID(ctx, reg.ID)
	if err != nil {
		return domain.Registration{}, err
	}
	fresh.ChallongeParticipantID = fmt.Sprintf("%d", pid)
	fresh.Status = domain.RegStatusAddedToBracket
	if err := s.st.UpdateRegistrationIfStatus(ctx, fresh, []domain.RegistrationStatus{
		domain.RegStatusConfirmed, domain.RegStatusAddedToBracket,
	}); err != nil {
		return domain.Registration{}, err
	}
	reg = fresh
	if existing {
		s.logf("challonge: linked %s to existing participant %d in tournament %s",
			user.Username, pid, ev.ChallongeTournamentID)
	} else {
		s.logf("challonge: added %s to tournament %s as participant %d",
			user.Username, ev.ChallongeTournamentID, pid)
	}
	return reg, nil
}

// addOrAdoptParticipant adds the player under their bracket name. If Challonge
// answers that the name is already on the bracket, it adopts that existing
// participant instead of failing (D104): the bracket is the source of truth,
// and the duplicate usually means a previous add reached Challonge before the
// app could store its id (a timed-out write, a crashed sync, or a hand-made
// entry at the desk). The returned flag says the id came from that lookup, so
// the caller can log it and the admin's sync still clears.
func (s *Service) addOrAdoptParticipant(ctx context.Context, tournamentID, name string) (int64, bool, error) {
	pid, err := s.api.AddParticipant(ctx, tournamentID, AddParticipantInput{Name: name})
	if err == nil {
		return pid, false, nil
	}
	if !errors.Is(err, ErrParticipantExists) {
		return 0, false, err
	}
	participants, listErr := s.api.ListParticipants(ctx, tournamentID)
	if listErr != nil {
		return 0, false, fmt.Errorf("%w (listing participants to find the existing entry failed: %v)", err, listErr)
	}
	for _, p := range participants {
		if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(name)) {
			return p.ID, true, nil
		}
	}
	return 0, false, fmt.Errorf("%w (no participant named %q was found on the bracket)", err, name)
}

// resolveBracket makes sure the event's linked bracket is identified: the stored
// Challonge id when there is one, otherwise the admin's link resolved once and
// persisted. An event with no link is ErrNoBracket — the app does not create
// tournaments (R6.2/D56), and the caller decides whether that is fatal.
func (s *Service) resolveBracket(ctx context.Context, ev domain.Event) (domain.Event, error) {
	if ev.ChallongeTournamentID != "" {
		return ev, nil
	}
	if ev.ChallongeURL == nil || strings.TrimSpace(*ev.ChallongeURL) == "" {
		return ev, domain.ErrNoBracket
	}
	tour, err := s.api.ResolveTournament(ctx, tournamentSlug(*ev.ChallongeURL))
	if err != nil {
		return ev, wrapChallonge(fmt.Sprintf("resolving bracket %q", *ev.ChallongeURL), err)
	}
	ev.ChallongeTournamentID = tour.ID
	url := tour.URL
	ev.ChallongeURL = &url
	if err := s.st.UpdateEvent(ctx, ev); err != nil {
		return ev, err
	}
	s.logf("challonge: bracket %s linked to %q (%s)", url, ev.Name, ev.ID)
	return ev, nil
}

// otwSuffix marks a player the desk verified as Arriving Late. It is a bracket
// display name only — the account's username, the participant id and the RP
// link are untouched — and it comes off when the desk marks them Verified.
const otwSuffix = " (OTW)"

// bracketName is the name a registration enters the bracket with: the app
// username, plus the OTW marker while the player is still on the way.
func bracketName(username string, mark domain.CheckinMark) string {
	if mark.ArrivingLate() {
		return username + otwSuffix
	}
	return username
}

// RenameInBracket rewrites a participant's bracket name to the account's
// username. It is the second half of the Arriving Late marker: the name was
// added with "(OTW)" and the suffix comes off once the desk marks the player
// Verified (R5.3). The Challonge participant id is unchanged, so the RP link
// survives the rename.
//
// A registration that never reached a bracket is a no-op: there is nothing to
// rename, and the event sync will add it under the current mark. A Challonge
// failure is returned wrapped as domain.ErrChallonge so the desk can report it
// without undoing the verification that already happened.
func (s *Service) RenameInBracket(ctx context.Context, regID string) error {
	reg, err := s.st.GetRegistrationByID(ctx, regID)
	if err != nil {
		return err
	}
	if reg.ChallongeParticipantID == "" {
		return nil
	}
	pid, err := strconv.ParseInt(reg.ChallongeParticipantID, 10, 64)
	if err != nil {
		return fmt.Errorf("registration %s has an invalid Challonge participant id %q", reg.ID, reg.ChallongeParticipantID)
	}
	ev, err := s.st.GetEvent(ctx, reg.EventID)
	if err != nil {
		return err
	}
	ev, err = s.resolveBracket(ctx, ev)
	if err != nil {
		return err
	}
	user, err := s.st.GetUserByID(ctx, reg.UserID)
	if err != nil {
		return err
	}
	if err := s.api.UpdateParticipant(ctx, ev.ChallongeTournamentID, pid, user.Username); err != nil {
		return wrapChallonge(fmt.Sprintf("renaming %s in bracket", user.Username), err)
	}
	s.logf("challonge: renamed participant %d to %s", pid, user.Username)
	return nil
}

// SyncFailure records one registration that could not be added to Challonge
// during an event-level sync (the registration stays confirmed / retryable).
type SyncFailure struct {
	RegistrationID string
	Username       string
	Error          string
}

// SyncStats summarises an event-level sync for the admin UI.
type SyncStats struct {
	BracketURL   string // the event's linked bracket
	Added        int    // verified participants newly added to Challonge
	AlreadyAdded int    // registrations already added_to_bracket (skipped)
	NotConfirmed int    // registrations not verified yet (skipped — only confirmed are added)
	Failures     []SyncFailure
}

// SyncConfirmedToBracket is the event-card action: add every verified
// participant to the bracket the admin linked (R6.5) — only confirmed ones, and
// each only once, so re-running it is idempotent. An event with no link is
// ErrNoBracket: nothing is created (R6.2/D56). A Challonge failure returns a
// wrapped domain.ErrChallonge when nothing could be added, and otherwise reports
// the per-registration failures (status still confirmed, so the admin can just
// run it again — AC-R6.3).
func (s *Service) SyncConfirmedToBracket(ctx context.Context, eventID string) (SyncStats, error) {
	stats := SyncStats{}
	ev, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return stats, err
	}
	ev, err = s.resolveBracket(ctx, ev)
	if err != nil {
		return stats, err
	}
	if ev.ChallongeURL != nil {
		stats.BracketURL = *ev.ChallongeURL
	}

	regs, err := s.st.ListRegistrationsByEvent(ctx, eventID)
	if err != nil {
		return stats, err
	}
	var firstErr error
	for _, reg := range regs {
		switch reg.Status {
		case domain.RegStatusAddedToBracket:
			stats.AlreadyAdded++
			continue
		case domain.RegStatusConfirmed:
		default:
			stats.NotConfirmed++
			continue
		}
		user, err := s.st.GetUserByID(ctx, reg.UserID)
		if err != nil {
			return stats, err // store inconsistency — abort rather than guess
		}
		name := bracketName(user.Username, reg.CheckinMark)
		pid, existing, err := s.addOrAdoptParticipant(ctx, ev.ChallongeTournamentID, name)
		if err != nil {
			wrapped := wrapChallonge(fmt.Sprintf("adding %s to bracket", name), err)
			if firstErr == nil {
				firstErr = wrapped
			}
			stats.Failures = append(stats.Failures, SyncFailure{
				RegistrationID: reg.ID, Username: user.Username, Error: wrapped.Error(),
			})
			continue
		}
		// Same re-read as the single add: the bracket call is slow, and the desk
		// may have pressed a mark while it was open.
		fresh, err := s.st.GetRegistrationByID(ctx, reg.ID)
		if err != nil {
			return stats, err
		}
		fresh.ChallongeParticipantID = fmt.Sprintf("%d", pid)
		fresh.Status = domain.RegStatusAddedToBracket
		if err := s.st.UpdateRegistrationIfStatus(ctx, fresh, []domain.RegistrationStatus{
			domain.RegStatusConfirmed, domain.RegStatusAddedToBracket,
		}); err != nil {
			return stats, err
		}
		stats.Added++
		if existing {
			s.logf("challonge: linked %s to existing participant %d in tournament %s",
				user.Username, pid, ev.ChallongeTournamentID)
		} else {
			s.logf("challonge: added %s to tournament %s as participant %d",
				user.Username, ev.ChallongeTournamentID, pid)
		}
	}
	// Nothing could be added (e.g. Challonge down): fail so the admin sees it
	// clearly and can retry (AC-R6.3). A partial sync returns 200 with the
	// per-registration failures surfaced in the response body.
	if stats.Added == 0 && firstErr != nil {
		return stats, firstErr
	}
	return stats, nil
}

// The match state and winner labels as they appear on a MatchRow. Exported so a
// consumer of the read-model (the RP sync, R10) does not retype the literals.
const (
	MatchComplete = "complete"
	WinnerPlayer1 = "player1"
	WinnerPlayer2 = "player2"
)

// MatchPlayer is one side of a listed match (R6.6).
type MatchPlayer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MatchRow is one match as shown by "view all matches". Stage is "group"
// (round-robin group stage) or "bracket" (double-elimination top cut). Winner
// is WinnerPlayer1 or WinnerPlayer2, or "" when the match has no decided winner
// (still open, or a bye's missing side).
type MatchRow struct {
	ID string `json:"id"`
	// PlayOrder is the bracket's own ordering, carried so the RP sync can store
	// it and the replay can fold newest-first (R10.2/D57).
	PlayOrder int64 `json:"play_order"`
	// PlayedAt is when the bracket recorded the result (Challonge's
	// timestamps.updated_at), carried so the RP sync can store it and both the
	// replay and the history can order inside a stage by real time (R9.5/R11.2).
	PlayedAt   *time.Time   `json:"played_at,omitempty"`
	Stage      string       `json:"stage"`
	Round      int          `json:"round"`
	Identifier string       `json:"identifier"`
	State      string       `json:"state"`
	Scores     string       `json:"scores"`
	Player1    *MatchPlayer `json:"player1,omitempty"`
	Player2    *MatchPlayer `json:"player2,omitempty"`
	Winner     string       `json:"winner"`
	// Draw marks a completed match nobody won on points — Challonge's `tie`
	// flag, or a scoreless 0–0 result. The sync leaves it out of RP (R10.4) and
	// the match list must not draw a winner's check on it.
	Draw bool `json:"draw"`
}

// EventMatchesView is the read-model behind the event's "view all matches"
// (R6.6). BracketURL is empty when the event has no Challonge bracket yet.
type EventMatchesView struct {
	BracketURL   string     `json:"bracket_url"`
	GroupTotal   int        `json:"group_total"`
	BracketTotal int        `json:"bracket_total"`
	Matches      []MatchRow `json:"matches"`
}

// expectedGroupMatches returns how many matches the group stage of a two-stage
// tournament creates, from Challonge's own format. Participants are counted per
// group id, so a group of n players contributes:
//
//   - Swiss: rounds × floor(n/2) — one bye when n is odd;
//   - round robin: iterations × n(n−1)/2 (iterations defaults to one).
//
// ok is false when the payload has no group-stage description, letting the
// caller keep the historical round-robin fallback for older tournaments.
func expectedGroupMatches(format *GroupStage, participants []Participant) (total int, ok bool) {
	if format == nil {
		return 0, false
	}
	byGroup := map[int64]int{}
	for _, p := range participants {
		if p.GroupID != nil {
			byGroup[*p.GroupID]++
		}
	}
	switch strings.ToLower(strings.TrimSpace(format.StageType)) {
	case "swiss":
		if format.SwissRounds <= 0 {
			return 0, false
		}
		for _, n := range byGroup {
			total += format.SwissRounds * (n / 2)
		}
	default: // round robin (Challonge's stage_type for it)
		iterations := format.RRIterations
		if iterations <= 0 {
			iterations = 1
		}
		for _, n := range byGroup {
			total += iterations * n * (n - 1) / 2
		}
	}
	return total, true
}

// ListEventMatches returns every match on an event's bracket — both the group
// stage and the double-elimination top cut — resolved with participant names
// and labelled by stage (AC-R6.6). It is fully paginated upstream so no match
// is silently dropped (the ELO-sync root cause). An event with no bracket yet
// returns an empty view with no error; Challonge failures surface as a wrapped
// domain.ErrChallonge (502).
func (s *Service) ListEventMatches(ctx context.Context, eventID string) (domain.Event, EventMatchesView, error) {
	// Matches is initialised, not nil: the read-model is serialised straight to
	// JSON, and `null` is not a list the clients can iterate (D82).
	view := EventMatchesView{Matches: []MatchRow{}}
	ev, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return ev, view, err
	}

	tid := ev.ChallongeTournamentID
	// Read the tournament as well as its participants: the group-stage options
	// tell us how many matches the group half has, which is the only way to tell
	// the stages apart on the flat match list (D106). Resolve by the stored id
	// when there is one, otherwise by the link the admin set.
	tour := Tournament{}
	if tid == "" {
		if ev.ChallongeURL == nil || strings.TrimSpace(*ev.ChallongeURL) == "" {
			return ev, view, nil // no bracket linked yet — nothing to list
		}
		resolved, err := s.api.ResolveTournament(ctx, tournamentSlug(*ev.ChallongeURL))
		if err != nil {
			return ev, view, wrapChallonge(fmt.Sprintf("resolving bracket %q", *ev.ChallongeURL), err)
		}
		tour = resolved
		tid = resolved.ID
	} else {
		resolved, err := s.api.ResolveTournament(ctx, tid)
		if err != nil {
			return ev, view, wrapChallonge("reading bracket format", err)
		}
		tour = resolved
	}
	view.BracketURL = tour.URL
	if view.BracketURL == "" && ev.ChallongeURL != nil {
		view.BracketURL = *ev.ChallongeURL
	}

	participants, err := s.api.ListParticipants(ctx, tid)
	if err != nil {
		return ev, view, wrapChallonge("listing bracket participants", err)
	}
	// A bracket that exists but has nobody in it yet cannot have matches, and
	// asking Challonge for them is a request the API does not always answer
	// gracefully. Return the empty view directly (D82): "View matches" on a
	// freshly linked bracket shows "no matches yet", not an error.
	if len(participants) == 0 {
		return ev, view, nil
	}
	raw, err := s.api.ListMatches(ctx, tid)
	if err != nil {
		return ev, view, wrapChallonge("listing bracket matches", err)
	}

	// Participants keep their group id once they reach the top cut, so the group
	// rosters are recoverable from the participant list. How many matches those
	// rosters produced depends on the format Challonge was given: a Swiss group
	// plays swiss_rounds × floor(n/2) games (the odd player gets a bye), while a
	// single round robin plays n(n−1)/2. Treating a 17-player Swiss group as a
	// round robin expects 136 games it never played and pushes the top cut into
	// the group prefix, which is exactly how every match was once labelled
	// "group" (D106).
	groupMatchTotal, formatKnown := expectedGroupMatches(tour.GroupStage, participants)
	if !formatKnown {
		// Older/single-stage payloads: fall back to the round-robin count. An
		// event with no group ids has no group matches, so the whole list is the
		// top cut.
		byGroup := map[int64]int{}
		for _, p := range participants {
			if p.GroupID != nil {
				byGroup[*p.GroupID]++
			}
		}
		for _, n := range byGroup {
			groupMatchTotal += n * (n - 1) / 2
		}
	}

	// Challonge creates the whole group schedule first and only generates the
	// DE bracket after the group stage is finalized, so the flat match list is
	// group matches first; sorting by match id makes that ordering explicit.
	sort.SliceStable(raw, func(i, j int) bool { return matchNum(raw[i].ID) < matchNum(raw[j].ID) })

	byID := map[int64]Participant{}
	for _, p := range participants {
		byID[p.ID] = p
	}
	for i, m := range raw {
		stage := domain.StageBracket
		if i < groupMatchTotal {
			stage = domain.StageGroup
		}
		row := MatchRow{
			ID: m.ID, PlayOrder: m.PlayOrder, PlayedAt: m.PlayedAt,
			Stage: stage, Round: m.Round,
			Identifier: m.Identifier, State: m.State, Scores: m.Scores,
		}
		row.Player1 = playerOf(byID, m.Player1ID)
		row.Player2 = playerOf(byID, m.Player2ID)
		row.Draw = m.State == MatchComplete && IsDraw(m.Scores, m.Tie)
		if row.Draw {
			// A draw has no winning side to highlight, whichever id Challonge
			// kept for the bracket's sake.
			row.Winner = ""
		} else {
			row.Winner = winnerLabel(m, row.Player1, row.Player2)
		}
		if stage == domain.StageGroup {
			view.GroupTotal++
		} else {
			view.BracketTotal++
		}
		view.Matches = append(view.Matches, row)
	}
	return ev, view, nil
}

func playerOf(byID map[int64]Participant, id *int64) *MatchPlayer {
	if id == nil {
		return nil
	}
	p, ok := byID[*id]
	if !ok {
		return &MatchPlayer{ID: fmt.Sprintf("%d", *id), Name: "?"}
	}
	return &MatchPlayer{ID: fmt.Sprintf("%d", p.ID), Name: p.Name}
}

// IsDraw reports whether a finished match is a draw (R10.4): either Challonge's
// own tie flag or a scoreless 0–0 result. The scoreless rule matters because
// Challonge still carries a winner_id on a 0–0 match so the bracket can
// advance, but no game was actually scored — in practice a no-show, so the RP
// sync leaves the match unrated rather than inventing a result for two players
// who never played. Spaces and either dash are tolerated because the score
// arrives as a display string ("0 - 0").
func IsDraw(scores string, tie bool) bool {
	if tie {
		return true
	}
	clean := strings.NewReplacer(" ", "", "–", "-", "—", "-").Replace(strings.TrimSpace(scores))
	return clean == "0-0"
}

// ScoreRounds reads the two round totals out of a Challonge score string
// ("4 - 3"), in the bracket's player-1, player-2 order (R8.7/D70). It reports
// false when the string does not hold exactly two totals, so a row with no
// usable score keeps the full rating swing and shows no score in the history.
// A scoreless 0–0 still parses as (0, 0) but is never rated (R10.4).
func ScoreRounds(scores string) (a, b int, ok bool) {
	fields := strings.FieldsFunc(strings.TrimSpace(scores), func(r rune) bool {
		return r < '0' || r > '9'
	})
	if len(fields) != 2 {
		return 0, 0, false
	}
	a, errA := strconv.Atoi(fields[0])
	b, errB := strconv.Atoi(fields[1])
	if errA != nil || errB != nil {
		return 0, 0, false
	}
	return a, b, true
}

func winnerLabel(m Match, p1, p2 *MatchPlayer) string {
	if m.WinnerID == nil {
		return ""
	}
	w := *m.WinnerID
	if p1 != nil && idStr(m.Player1ID) == idStr(&w) {
		return WinnerPlayer1
	}
	if p2 != nil && idStr(m.Player2ID) == idStr(&w) {
		return WinnerPlayer2
	}
	// Only one side known (e.g. a bye) — the sole player is the winner.
	if p1 != nil && p2 == nil && idStr(m.Player1ID) == idStr(&w) {
		return WinnerPlayer1
	}
	return ""
}

func idStr(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

func matchNum(id string) int64 {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// wrapChallonge labels any adapter failure with context while preserving a
// wrapped domain.ErrChallonge when the adapter already reported one.
func wrapChallonge(what string, err error) error {
	if errors.Is(err, domain.ErrChallonge) {
		return fmt.Errorf("%s: %w", what, err)
	}
	return fmt.Errorf("%s: %w", what, domain.ErrChallonge)
}

// tournamentSlug extracts the Challonge identifier from a bracket URL such as
// https://challonge.com/<slug> or https://<sub>.challonge.com/<slug>.
func tournamentSlug(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexByte(s, '?'); i >= 0 {
		s = s[:i]
	}
	s = strings.Trim(s, "/")
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	return s
}
