// Package bracket implements SPEC R6 — adding confirmed participants to the
// event's Challonge bracket, auto-creating it when the event has none yet. The
// bracket is Challonge's two-stage format (round-robin group stage →
// double-elimination top cut), the shape real Beytenzorg events use. Challonge
// is the bracket tool and stays the source of truth for brackets (SPEC D4/D5).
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
}

// CreateTournamentInput describes the auto-created two-stage bracket (SPEC R6.2:
// closed public registration — admins add everyone). The Challonge url slug is
// left to Challonge to generate; the returned full URL is stored.
type CreateTournamentInput struct {
	Name string // e.g. "Blaze Cup · Groups → Double Elim"
}

// AddParticipantInput identifies a player for the bracket. SPEC R6.1: add by
// email + username.
type AddParticipantInput struct {
	Name  string
	Email string
}

// Participant is one player on the bracket (R6.6 match listing).
type Participant struct {
	ID      int64
	Name    string
	GroupID *int64 // set during the group stage; identifies which RR group they were in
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
	Player1ID *int64
	Player2ID *int64
	WinnerID  *int64
}

// API is the Challonge boundary. Implementations: a real HTTP v2.1 client
// authenticated with the account's classic API key (CHALLONGE_API_KEY via the
// documented Authorization-Type: v1 headers — challonge.go) or a test double.
type API interface {
	// CreateTournament auto-creates the event's two-stage bracket (round-robin
	// groups → double-elimination top cut) and returns its Challonge id + url.
	CreateTournament(ctx context.Context, in CreateTournamentInput) (Tournament, error)
	// ResolveTournament looks up an existing bracket by its Challonge id or url
	// slug (used when an admin pre-linked an event before R6).
	ResolveTournament(ctx context.Context, idOrSlug string) (Tournament, error)
	// AddParticipant adds a player and returns the Challonge participant id.
	AddParticipant(ctx context.Context, tournamentID string, in AddParticipantInput) (int64, error)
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
// (CHALLONGE_API_KEY) the real adapter returns a clear domain.ErrChallonge so
// registrations stay retryable (R6.3).
func NewService(st store.Store, opts ...Option) *Service {
	sv := &Service{
		st: st, api: newHTTPAPI(), logf: log.Printf, now: time.Now,
	}
	for _, o := range opts {
		o(sv)
	}
	return sv
}

// AddToBracket adds a confirmed registration to its event's Challonge bracket
// (AC-R6.1). When the event has no bracket yet it is auto-created first
// (AC-R6.2). Every Challonge failure is surfaced as a wrapped domain.ErrChallonge
// and the registration stays `confirmed`, so the admin can retry (AC-R6.3).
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

	if ev.ChallongeTournamentID == "" {
		ev, err = s.ensureTournamentAndPersist(ctx, ev)
		if err != nil {
			return domain.Registration{}, err
		}
	}

	pid, err := s.api.AddParticipant(ctx, ev.ChallongeTournamentID,
		AddParticipantInput{Name: user.Username, Email: user.Email})
	if err != nil {
		return domain.Registration{}, wrapChallonge(fmt.Sprintf("adding %s (%s) to bracket", user.Username, user.Email), err)
	}
	reg.ChallongeParticipantID = fmt.Sprintf("%d", pid)
	reg.Status = domain.RegStatusAddedToBracket
	if err := s.st.UpdateRegistration(ctx, reg); err != nil {
		return domain.Registration{}, err
	}
	s.logf("challonge: added %s (%s) to tournament %s as participant %d",
		user.Username, user.Email, ev.ChallongeTournamentID, pid)
	return reg, nil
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
	BracketURL     string // bracket link (created, resolved, or already linked)
	CreatedBracket bool   // true when this sync auto-created the two-stage bracket
	Added          int    // confirmed participants newly added to Challonge
	AlreadyAdded   int    // registrations already added_to_bracket (skipped)
	NotConfirmed   int    // registrations not confirmed yet (skipped — only confirmed are added)
	Failures       []SyncFailure
}

// SyncConfirmedToBracket is the event-card action: make sure the event has a
// Challonge two-stage bracket (creating it when none exists yet), then add every
// confirmed participant to it — only confirmed ones, and each only once. It is
// idempotent: re-running skips registrations already added_to_bracket. When the
// bracket itself cannot be ensured (Challonge down) it returns a wrapped
// domain.ErrChallonge and nothing changes. If Challonge fails part-way, the
// registrations that were added stay added and the rest are reported in
// Failures (status still confirmed) so the admin can just run it again.
func (s *Service) SyncConfirmedToBracket(ctx context.Context, eventID string) (SyncStats, error) {
	stats := SyncStats{}
	ev, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return stats, err
	}
	if ev.ChallongeTournamentID == "" {
		ev, err = s.ensureTournamentAndPersist(ctx, ev)
		if err != nil {
			return stats, err
		}
		stats.CreatedBracket = true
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
		pid, err := s.api.AddParticipant(ctx, ev.ChallongeTournamentID,
			AddParticipantInput{Name: user.Username, Email: user.Email})
		if err != nil {
			wrapped := wrapChallonge(fmt.Sprintf("adding %s to bracket", user.Username), err)
			if firstErr == nil {
				firstErr = wrapped
			}
			stats.Failures = append(stats.Failures, SyncFailure{
				RegistrationID: reg.ID, Username: user.Username, Error: wrapped.Error(),
			})
			continue
		}
		reg.ChallongeParticipantID = fmt.Sprintf("%d", pid)
		reg.Status = domain.RegStatusAddedToBracket
		if err := s.st.UpdateRegistration(ctx, reg); err != nil {
			return stats, err
		}
		stats.Added++
		s.logf("challonge: added %s (%s) to tournament %s as participant %d",
			user.Username, user.Email, ev.ChallongeTournamentID, pid)
	}
	// Nothing could be added (e.g. Challonge down): fail so the admin sees it
	// clearly and can retry (AC-R6.3). A partial sync returns 200 with the
	// per-registration failures surfaced in the response body.
	if stats.Added == 0 && firstErr != nil {
		return stats, firstErr
	}
	return stats, nil
}

// ensureTournamentAndPersist makes sure the event has a two-stage bracket and
// stores its id + URL on the event, returning the updated event.
func (s *Service) ensureTournamentAndPersist(ctx context.Context, ev domain.Event) (domain.Event, error) {
	tour, err := s.ensureTournament(ctx, ev)
	if err != nil {
		return ev, err
	}
	ev.ChallongeTournamentID = tour.ID
	url := tour.URL
	ev.ChallongeURL = &url
	if err := s.st.UpdateEvent(ctx, ev); err != nil {
		return ev, err
	}
	s.logf("challonge: two-stage bracket %s ready for %q (%s)", url, ev.Name, ev.ID)
	return ev, nil
}

// ensureTournament returns the event's bracket, resolving an admin's
// pre-existing Challonge link or auto-creating the two-stage bracket (D5).
func (s *Service) ensureTournament(ctx context.Context, ev domain.Event) (Tournament, error) {
	if ev.ChallongeURL != nil && strings.TrimSpace(*ev.ChallongeURL) != "" {
		slug := tournamentSlug(*ev.ChallongeURL)
		tour, err := s.api.ResolveTournament(ctx, slug)
		if err != nil {
			return Tournament{}, wrapChallonge(fmt.Sprintf("resolving bracket %q", *ev.ChallongeURL), err)
		}
		return tour, nil
	}
	tour, err := s.api.CreateTournament(ctx, CreateTournamentInput{
		Name: fmt.Sprintf("%s · Groups → Double Elim", ev.Name),
	})
	if err != nil {
		return Tournament{}, wrapChallonge("auto-creating the two-stage bracket", err)
	}
	return tour, nil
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
	PlayOrder  int64        `json:"play_order"`
	Stage      string       `json:"stage"`
	Round      int          `json:"round"`
	Identifier string       `json:"identifier"`
	State      string       `json:"state"`
	Scores     string       `json:"scores"`
	Player1    *MatchPlayer `json:"player1,omitempty"`
	Player2    *MatchPlayer `json:"player2,omitempty"`
	Winner     string       `json:"winner"`
}

// EventMatchesView is the read-model behind the event's "view all matches"
// (R6.6). BracketURL is empty when the event has no Challonge bracket yet.
type EventMatchesView struct {
	BracketURL   string     `json:"bracket_url"`
	GroupTotal   int        `json:"group_total"`
	BracketTotal int        `json:"bracket_total"`
	Matches      []MatchRow `json:"matches"`
}

// ListEventMatches returns every match on an event's bracket — both the group
// stage and the double-elimination top cut — resolved with participant names
// and labelled by stage (AC-R6.6). It is fully paginated upstream so no match
// is silently dropped (the ELO-sync root cause). An event with no bracket yet
// returns an empty view with no error; Challonge failures surface as a wrapped
// domain.ErrChallonge (502).
func (s *Service) ListEventMatches(ctx context.Context, eventID string) (domain.Event, EventMatchesView, error) {
	var view EventMatchesView
	ev, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return ev, view, err
	}

	tid := ev.ChallongeTournamentID
	if tid == "" {
		if ev.ChallongeURL == nil || strings.TrimSpace(*ev.ChallongeURL) == "" {
			return ev, view, nil // no bracket linked yet — nothing to list
		}
		tour, err := s.api.ResolveTournament(ctx, tournamentSlug(*ev.ChallongeURL))
		if err != nil {
			return ev, view, wrapChallonge(fmt.Sprintf("resolving bracket %q", *ev.ChallongeURL), err)
		}
		tid = tour.ID
		view.BracketURL = tour.URL
	}
	if view.BracketURL == "" && ev.ChallongeURL != nil {
		view.BracketURL = *ev.ChallongeURL
	}

	participants, err := s.api.ListParticipants(ctx, tid)
	if err != nil {
		return ev, view, wrapChallonge("listing bracket participants", err)
	}
	raw, err := s.api.ListMatches(ctx, tid)
	if err != nil {
		return ev, view, wrapChallonge("listing bracket matches", err)
	}

	// Participants keep their group id once they reach the top cut, so the RR
	// group rosters are recoverable from the participant list. A round robin of
	// n players is n(n-1)/2 matches (single iteration — the Beytenzorg format).
	byGroup := map[int64]int{}
	for _, p := range participants {
		if p.GroupID != nil {
			byGroup[*p.GroupID]++
		}
	}
	groupMatchTotal := 0
	for _, n := range byGroup {
		groupMatchTotal += n * (n - 1) / 2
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
		stage := "bracket"
		if i < groupMatchTotal {
			stage = "group"
		}
		row := MatchRow{
			ID: m.ID, PlayOrder: m.PlayOrder, Stage: stage, Round: m.Round,
			Identifier: m.Identifier, State: m.State, Scores: m.Scores,
		}
		row.Player1 = playerOf(byID, m.Player1ID)
		row.Player2 = playerOf(byID, m.Player2ID)
		row.Winner = winnerLabel(m, row.Player1, row.Player2)
		if stage == "group" {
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
