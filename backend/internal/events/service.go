// Package events implements SPEC R2 — seasons & events.
package events

import (
	"context"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// Service contains the season/event use-cases of SPEC R2.
type Service struct {
	st  store.Store
	now func() time.Time // lets tests pin the reference time for "current season"
}

// NewService wires an events Service.
func NewService(st store.Store) *Service {
	return &Service{st: st, now: time.Now}
}

// SeasonInput describes a new season.
type SeasonInput struct {
	Name     string
	StartsAt time.Time
	EndsAt   time.Time
}

func (s *Service) CreateSeason(ctx context.Context, in SeasonInput) (domain.Season, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return domain.Season{}, domain.ErrInvalidInput
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
		return domain.Season{}, domain.ErrInvalidInput
	}
	sn := domain.Season{
		ID: id.New(), Name: in.Name, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
		CreatedAt: s.now().UTC(),
	}
	return s.st.CreateSeason(ctx, sn)
}

func (s *Service) ListSeasons(ctx context.Context) ([]domain.Season, error) {
	return s.st.ListSeasons(ctx)
}

// EventInput describes creating or updating an event.
//   - On create: Status defaults to draft when empty; IsRated nil means true
//     (D36 — everything managed here is rated); DeckSize defaults to 1 (a "1G"
//     event) when 0 or negative.
//   - On update: empty scalars mean "keep existing"; IsRated nil means keep;
//     DeckSize 0 or negative means keep the existing format.
type EventInput struct {
	SeasonID     string
	Name         string
	Date         time.Time
	Location     string
	Notes        string
	PriceIDR     int64
	DeckSize     int
	Status       domain.EventStatus
	IsRated      *bool
	ChallongeURL *string
}

// CreateEvent creates an event in an existing season (AC-R2.1).
func (s *Service) CreateEvent(ctx context.Context, in EventInput) (domain.Event, error) {
	if _, err := s.st.GetSeason(ctx, in.SeasonID); err != nil {
		return domain.Event{}, err // ErrNotFound bubbles up as "season not found"
	}
	// Rated by default (D36): an event built through the web app is always a
	// ranked event — an unrated one is run in plain Challonge, where its matches
	// never reach us. The field stays settable for the day we need otherwise.
	isRated := true
	if in.IsRated != nil {
		isRated = *in.IsRated
	}
	deck := in.DeckSize
	if deck < 1 {
		deck = 1
	}
	ev, err := buildEvent(in.SeasonID, in.Name, in.Date, in.Location, in.Notes,
		in.PriceIDR, deck, firstNonEmpty(in.Status, domain.EventStatusDraft), isRated, in.ChallongeURL)
	if err != nil {
		return domain.Event{}, err
	}
	ev.ID = id.New()
	ev.CreatedAt = s.now().UTC()
	return s.st.CreateEvent(ctx, ev)
}

// UpdateEvent applies an admin edit to an existing event. Empty scalar fields
// in the payload keep their current values.
func (s *Service) UpdateEvent(ctx context.Context, eventID string, in EventInput) (domain.Event, error) {
	existing, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return domain.Event{}, err
	}
	name := firstNonEmpty(in.Name, existing.Name)
	location := firstNonEmpty(in.Location, existing.Location)
	notes := firstNonEmpty(in.Notes, existing.Notes)
	date := in.Date
	if date.IsZero() {
		date = existing.Date
	}
	price := in.PriceIDR
	if price == 0 {
		price = existing.PriceIDR
	}
	deck := in.DeckSize
	if deck < 1 {
		deck = existing.DeckSize
	}
	if deck < 1 {
		deck = 1
	}
	status := firstNonEmpty(in.Status, existing.Status)
	isRated := existing.IsRated
	if in.IsRated != nil {
		isRated = *in.IsRated
	}
	url := in.ChallongeURL
	if url == nil {
		url = existing.ChallongeURL
	}
	ev, err := buildEvent(existing.SeasonID, name, date, location, notes, price, deck, status, isRated, url)
	if err != nil {
		return domain.Event{}, err
	}
	ev.ID = existing.ID
	// Keep the bracket id unless the Challonge link itself changed; a new link
	// is (re)resolved or auto-created on the next add-to-bracket (R6).
	if in.ChallongeURL != nil {
		ev.ChallongeTournamentID = ""
	} else {
		ev.ChallongeTournamentID = existing.ChallongeTournamentID
	}
	return ev, s.st.UpdateEvent(ctx, ev)
}

func buildEvent(seasonID, name string, date time.Time, location, notes string,
	price int64, deckSize int, status domain.EventStatus, isRated bool, url *string) (domain.Event, error) {
	if strings.TrimSpace(seasonID) == "" || strings.TrimSpace(name) == "" || date.IsZero() {
		return domain.Event{}, domain.ErrInvalidInput
	}
	if price < 0 || deckSize < 1 {
		return domain.Event{}, domain.ErrInvalidInput
	}
	switch status {
	case domain.EventStatusDraft, domain.EventStatusOpen, domain.EventStatusClosed, domain.EventStatusCompleted:
	default:
		return domain.Event{}, domain.ErrInvalidInput
	}
	return domain.Event{
		SeasonID: seasonID, Name: name, Date: date, Location: location,
		Notes: notes, PriceIDR: price, DeckSize: deckSize, Status: status,
		IsRated: isRated, ChallongeURL: url,
	}, nil
}

func firstNonEmpty[T comparable](a, b T) T {
	var zero T
	if a == zero {
		return b
	}
	return a
}

// ListAllEvents returns every event across all seasons (admin view, includes
// drafts and completed events the public list hides).
func (s *Service) ListAllEvents(ctx context.Context) ([]domain.Event, error) {
	return s.st.ListEvents(ctx)
}

// CurrentSeason returns the season whose window contains now, else the most
// recent season, else ErrNotFound.
func (s *Service) CurrentSeason(ctx context.Context) (domain.Season, error) {
	all, err := s.st.ListSeasons(ctx)
	if err != nil {
		return domain.Season{}, err
	}
	if len(all) == 0 {
		return domain.Season{}, domain.ErrNotFound
	}
	now := s.now()
	var active *domain.Season
	var latest *domain.Season
	for i := range all {
		sn := &all[i]
		if active == nil && !sn.StartsAt.After(now) && sn.EndsAt.After(now) {
			active = sn
		}
		if latest == nil || sn.StartsAt.After(latest.StartsAt) {
			latest = sn
		}
	}
	if active != nil {
		return *active, nil
	}
	return *latest, nil
}

// ListPublicEvents returns the season's events a participant may see. When
// seasonID is empty it uses the current season. Public = open or closed
// (draft/completed are excluded).
func (s *Service) ListPublicEvents(ctx context.Context, seasonID string) ([]domain.Event, domain.Season, error) {
	if seasonID == "" {
		cur, err := s.CurrentSeason(ctx)
		if err != nil {
			return nil, domain.Season{}, err
		}
		seasonID = cur.ID
	}
	all, err := s.st.ListEvents(ctx)
	if err != nil {
		return nil, domain.Season{}, err
	}
	out := []domain.Event{}
	for _, e := range all {
		if e.SeasonID != seasonID {
			continue
		}
		if e.Status == domain.EventStatusOpen || e.Status == domain.EventStatusClosed {
			out = append(out, e)
		}
	}
	season, err := s.st.GetSeason(ctx, seasonID)
	if err != nil {
		return out, domain.Season{}, domain.ErrNotFound
	}
	return out, season, nil
}
