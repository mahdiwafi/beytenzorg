// Package bracket implements SPEC R6 — adding confirmed participants to the
// event's Stage 1 (Round Robin) Challonge bracket, auto-creating that bracket
// when the event has none yet. Challonge is the bracket tool and stays the
// source of truth for brackets (SPEC D4/D5).
package bracket

import (
	"context"
	"errors"
	"fmt"
	"log"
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

// CreateTournamentInput describes the auto-created Stage 1 (Round Robin)
// bracket (SPEC R6.2: round robin, closed public registration). The Challonge
// url slug is left to Challonge to generate; the returned full URL is stored.
type CreateTournamentInput struct {
	Name             string // e.g. "Blaze Cup · Stage 1 (Round Robin)"
	TournamentType   string // "round robin"
	RegistrationType string // "closed" — admins add everyone
}

// AddParticipantInput identifies a player for the Stage 1 bracket. SPEC R6.1:
// add by email + username.
type AddParticipantInput struct {
	Name  string
	Email string
}

// API is the Challonge boundary. Implementations: a real HTTP v2.1 client
// authenticated with the account's classic API key (CHALLONGE_API_KEY via the
// documented Authorization-Type: v1 headers — challonge.go) or a test double.
type API interface {
	// CreateTournament auto-creates a bracket and returns its Challonge id + url.
	CreateTournament(ctx context.Context, in CreateTournamentInput) (Tournament, error)
	// ResolveTournament looks up an existing bracket by its Challonge id or url
	// slug (used when an admin pre-linked an event before R6).
	ResolveTournament(ctx context.Context, idOrSlug string) (Tournament, error)
	// AddParticipant adds a player and returns the Challonge participant id.
	AddParticipant(ctx context.Context, tournamentID string, in AddParticipantInput) (int64, error)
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

// AddToBracket adds a confirmed registration to its event's Stage 1 bracket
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
	CreatedBracket bool   // true when this sync auto-created the Stage 1 bracket
	Added          int    // confirmed participants newly added to Challonge
	AlreadyAdded   int    // registrations already added_to_bracket (skipped)
	NotConfirmed   int    // registrations not confirmed yet (skipped — only confirmed are added)
	Failures       []SyncFailure
}

// SyncConfirmedToBracket is the event-card action: make sure the event has a
// Stage 1 Challonge bracket (creating it when none exists yet), then add every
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

// ensureTournamentAndPersist makes sure the event has a Stage 1 bracket and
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
	s.logf("challonge: stage 1 bracket %s ready for %q (%s)", url, ev.Name, ev.ID)
	return ev, nil
}

// ensureTournament returns the event's Stage 1 bracket, resolving an admin's
// pre-existing Challonge link or auto-creating a round-robin bracket (D5).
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
		Name:             fmt.Sprintf("%s · Stage 1 (Round Robin)", ev.Name),
		TournamentType:   "round robin",
		RegistrationType: "closed",
	})
	if err != nil {
		return Tournament{}, wrapChallonge("auto-creating stage 1 bracket", err)
	}
	return tour, nil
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
