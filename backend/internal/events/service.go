// Package events implements SPEC R2 — seasons & events.
package events

import (
	"context"
	"errors"
	neturl "net/url"
	"sort"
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
//     DeckSize 0 or negative means keep the existing format. SeasonID may move
//     the event to another season (the leaderboard it counts toward) until
//     results have been synced; ChallongeURL nil means keep and an empty
//     string clears the link (R2.8).
type EventInput struct {
	SeasonID string
	Name     string
	Date     time.Time
	Location string
	Notes    string
	PriceIDR int64
	// PriceIDRSet lets an update store 0 as a real price (a free event). The
	// zero value keeps the existing price, which is what an omitted JSON field
	// means; create ignores it.
	PriceIDRSet  bool
	DeckSize     int
	Status       domain.EventStatus
	IsRated      *bool
	ChallongeURL *string
}

// joinCodeLen is the length of an event's share code (R2.4). It is the same
// eight characters and the same alphabet as a registration's proof code, so the
// two read identically off a phone screen.
const joinCodeLen = 8

// CreateEvent creates an event in an existing season (AC-R2.1), minting the
// join code that makes it shareable (R2.4).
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
	for i := 0; i < 10; i++ {
		ev.JoinCode = id.Code(joinCodeLen)
		created, err := s.st.CreateEvent(ctx, ev)
		if err == nil {
			return created, nil
		}
		if !errors.Is(err, domain.ErrJoinCodeTaken) {
			return domain.Event{}, err
		}
	}
	return domain.Event{}, domain.ErrInvalidInput
}

// UpdateEvent applies an admin edit to an existing event. Empty scalar fields
// in the payload keep their current values.
func (s *Service) UpdateEvent(ctx context.Context, eventID string, in EventInput) (domain.Event, error) {
	existing, err := s.st.GetEvent(ctx, eventID)
	if err != nil {
		return domain.Event{}, err
	}
	// R2.8 — the event's season is the leaderboard it feeds and can be
	// corrected after creation. It is fixed once results have been synced:
	// match rows already carry the season they were folded into, so moving the
	// event would split its results across two boards.
	seasonID := existing.SeasonID
	if in.SeasonID != "" && in.SeasonID != existing.SeasonID {
		season, err := s.st.GetSeason(ctx, in.SeasonID)
		if err != nil {
			return domain.Event{}, err
		}
		hasResults, err := s.st.EventHasMatches(ctx, eventID)
		if err != nil {
			return domain.Event{}, err
		}
		if hasResults {
			return domain.Event{}, domain.ErrEventHasResults
		}
		existing.SeasonName = season.Name
		seasonID = season.ID
	}
	name := firstNonEmpty(in.Name, existing.Name)
	location := firstNonEmpty(in.Location, existing.Location)
	notes := firstNonEmpty(in.Notes, existing.Notes)
	date := in.Date
	if date.IsZero() {
		date = existing.Date
	}
	price := in.PriceIDR
	if price == 0 && !in.PriceIDRSet {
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
	ev, err := buildEvent(seasonID, name, date, location, notes, price, deck, status, isRated, url)
	if err != nil {
		return domain.Event{}, err
	}
	ev.ID = existing.ID
	// Carry the joined season name so the response can render immediately.
	ev.SeasonName = existing.SeasonName
	ev.CreatedAt = existing.CreatedAt
	// The join code is minted once and never re-rolled: a link already shared in
	// a group chat has to keep opening the same event (R2.4).
	ev.JoinCode = existing.JoinCode
	// Keep the resolved bracket id when the link is unchanged — an edit that
	// only fixes a name must not require another Challonge lookup, and must not
	// forget the bracket while Challonge is down. A new or cleared link drops
	// the id, and the next add/sync resolves it (R6). The app never creates a
	// tournament (D56/D92).
	if sameBracketURL(existing.ChallongeURL, ev.ChallongeURL) {
		ev.ChallongeTournamentID = existing.ChallongeTournamentID
	} else {
		ev.ChallongeTournamentID = ""
	}
	return ev, s.st.UpdateEvent(ctx, ev)
}

func buildEvent(seasonID, name string, date time.Time, location, notes string,
	price int64, deckSize int, status domain.EventStatus, isRated bool, url *string) (domain.Event, error) {
	if strings.TrimSpace(seasonID) == "" || strings.TrimSpace(name) == "" || date.IsZero() {
		return domain.Event{}, domain.ErrInvalidInput
	}
	bracketURL, ok := safeBracketURL(url)
	if !ok {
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
		IsRated: isRated, ChallongeURL: bracketURL,
	}, nil
}

// safeBracketURL accepts only an absolute http(s) link, or none at all. The URL
// is rendered as an anchor on public event cards, so a stored javascript: or
// data: value would be script execution for every visitor who clicks "Bracket"
// — a stored XSS even though only an admin can type it. An empty value clears
// the link.
// sameBracketURL compares two normalized links, treating two nils (or two
// empty strings) as unchanged.
func sameBracketURL(a, b *string) bool {
	av, bv := "", ""
	if a != nil {
		av = *a
	}
	if b != nil {
		bv = *b
	}
	return av == bv
}

func safeBracketURL(url *string) (*string, bool) {
	if url == nil {
		return nil, true
	}
	trimmed := strings.TrimSpace(*url)
	if trimmed == "" {
		return nil, true
	}
	u, err := neturl.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return &trimmed, true
}

func firstNonEmpty[T comparable](a, b T) T {
	var zero T
	if a == zero {
		return b
	}
	return a
}

// ResolveJoinCode turns a share link's code into the event it opens (AC-R2.4).
// It is public: the QR carries the code and nothing else, so a stranger holding
// the link must get the event without an account. Case and surrounding spaces
// are forgiven the way the proof code forgives them (D39) — the code is read off
// a shared image and retyped by hand, and "blaz3cup" is not a different event.
func (s *Service) ResolveJoinCode(ctx context.Context, code string) (domain.Event, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return domain.Event{}, domain.ErrNotFound
	}
	return s.st.GetEventByJoinCode(ctx, code)
}

// BackfillJoinCodes gives a join code to every event that predates R2.4 (the
// column defaults to empty for those rows). It runs once at boot and is
// idempotent: events that already have a code are left exactly as they are, so a
// link already shared keeps working. Without it, an older deployment would have
// events nobody can share a link to.
func (s *Service) BackfillJoinCodes(ctx context.Context) error {
	all, err := s.st.ListEvents(ctx)
	if err != nil {
		return err
	}
	for _, ev := range all {
		if ev.JoinCode != "" {
			continue
		}
		for i := 0; i < 10; i++ {
			ev.JoinCode = id.Code(joinCodeLen)
			err := s.st.UpdateEvent(ctx, ev)
			if err == nil {
				break
			}
			if !errors.Is(err, domain.ErrJoinCodeTaken) {
				return err
			}
		}
	}
	return nil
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

// DefaultSeason is the season the public app treats as current (D77): the
// admin's pinned season when one is set, otherwise the date-based CurrentSeason.
// A pin that no longer resolves (a season removed out from under it) falls back
// rather than taking the public board down with it.
func (s *Service) DefaultSeason(ctx context.Context) (domain.Season, error) {
	pinned, err := s.st.DefaultSeasonID(ctx)
	if err != nil {
		return domain.Season{}, err
	}
	if pinned != "" {
		sn, err := s.st.GetSeason(ctx, pinned)
		switch {
		case err == nil:
			return sn, nil
		case !errors.Is(err, domain.ErrNotFound):
			return domain.Season{}, err
		}
	}
	return s.CurrentSeason(ctx)
}

// DefaultSeasonID reports the pin itself, "" when the admin has not set one.
func (s *Service) DefaultSeasonID(ctx context.Context) (string, error) {
	return s.st.DefaultSeasonID(ctx)
}

// SetDefaultSeason pins the season shown by default ("" clears the pin).
func (s *Service) SetDefaultSeason(ctx context.Context, seasonID string) error {
	if seasonID != "" {
		if _, err := s.st.GetSeason(ctx, seasonID); err != nil {
			return err
		}
	}
	return s.st.SetDefaultSeasonID(ctx, seasonID)
}

// ListPublicEvents returns the events a participant may see: every open or
// closed event, across every season. Completed events are history and drafts
// have not been announced, so both stay out of the list (D81). The event's own
// season travels on the row (`season_id`/`season_name`), which lets a bracket
// from an older season sit beside this season's events without either one being
// credited to the other. seasonID optionally narrows the list to one season.
func (s *Service) ListPublicEvents(ctx context.Context, seasonID string) ([]domain.Event, error) {
	all, err := s.st.ListEvents(ctx)
	if err != nil {
		return nil, err
	}
	out := []domain.Event{}
	for _, e := range all {
		if seasonID != "" && e.SeasonID != seasonID {
			continue
		}
		if e.Status == domain.EventStatusOpen || e.Status == domain.EventStatusClosed {
			out = append(out, e)
		}
	}
	// A list that spans seasons needs an order the reader can act on: events
	// still open for registration first (soonest first), then closed ones with
	// the most recent at the top.
	sort.SliceStable(out, func(i, j int) bool {
		io, jo := out[i].Status == domain.EventStatusOpen, out[j].Status == domain.EventStatusOpen
		if io != jo {
			return io
		}
		if io {
			return out[i].Date.Before(out[j].Date)
		}
		return out[i].Date.After(out[j].Date)
	})
	return out, nil
}
