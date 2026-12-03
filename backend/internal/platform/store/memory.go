package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// MemoryStore is an in-memory Store for tests and single-node dev.
type MemoryStore struct {
	mu   sync.RWMutex
	byID map[string]domain.User
	byEm map[string]string // email -> id
	byUn map[string]string // username -> id

	seasonsByID   map[string]domain.Season
	seasonsByName map[string]string // name -> id
	defaultSeason string            // D77 — "" when the admin has not pinned one

	eventsByID map[string]domain.Event

	regsByID       map[string]domain.Registration
	regByEventUser map[string]string // "<eventID>|<userID>" -> registration id
	proofCodeOwner map[string]string // proof code -> registration id

	partsByID   map[string]domain.BeyPart
	partByUniq  map[string]string // "<type>|<name>" -> part id
	beysByID    map[string]domain.Bey
	beysByRegID map[string][]string // registration id -> bey ids (insertion order)

	regPhotoByID map[string]regPhoto // registration id -> deck photo
	avatarByID   map[string]regPhoto // user id -> avatar (R11.3)

	ratingsByKey map[string]domain.PlayerRating // "<seasonID>|<userID>" -> rating
	matchesByID  map[string]domain.MatchResult
	matchByExt   map[string]string // "<source>|<externalID>" -> match id

	// R15/D108 families. membersByID is keyed by user id, which is what makes
	// "one family per player" a property of the store rather than a service
	// convention.
	familiesByID       map[string]domain.Family
	familyByManager    map[string]string                // manager user id -> family id
	familyByMember     map[string]string                // member user id -> family id (incl. leader)
	familyMembers      map[string][]domain.FamilyMember // family id -> members in join order
	familyInvitesByID  map[string]domain.FamilyInvite
	familyInviteByHash map[string]string // token hash -> invite id
}

type regPhoto struct {
	data []byte
	ct   string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:           map[string]domain.User{},
		byEm:           map[string]string{},
		byUn:           map[string]string{},
		seasonsByID:    map[string]domain.Season{},
		seasonsByName:  map[string]string{},
		eventsByID:     map[string]domain.Event{},
		regsByID:       map[string]domain.Registration{},
		regByEventUser: map[string]string{},
		proofCodeOwner: map[string]string{},

		partsByID:   map[string]domain.BeyPart{},
		partByUniq:  map[string]string{},
		beysByID:    map[string]domain.Bey{},
		beysByRegID: map[string][]string{},

		regPhotoByID: map[string]regPhoto{},
		avatarByID:   map[string]regPhoto{},

		ratingsByKey: map[string]domain.PlayerRating{},
		matchesByID:  map[string]domain.MatchResult{},
		matchByExt:   map[string]string{},

		familiesByID:       map[string]domain.Family{},
		familyByManager:    map[string]string{},
		familyByMember:     map[string]string{},
		familyMembers:      map[string][]domain.FamilyMember{},
		familyInvitesByID:  map[string]domain.FamilyInvite{},
		familyInviteByHash: map[string]string{},
	}
}

// --- users (R1) ---

// CreateUser is the plain insert; the bootstrap variant below owns the one
// implementation, so the two can never drift on uniqueness or ID assignment.
func (m *MemoryStore) CreateUser(ctx context.Context, u domain.User) error {
	_, err := m.CreateUserBootstrapping(ctx, u, false)
	return err
}

func (m *MemoryStore) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byEm[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.byID[id], nil
}

func (m *MemoryStore) GetUserByID(_ context.Context, id string) (domain.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.byID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *MemoryStore) GetUserByUsername(_ context.Context, username string) (domain.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byUn[strings.ToLower(username)]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.byID[id], nil
}

func (m *MemoryStore) UpdateUser(_ context.Context, u domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.byID[u.ID]
	if !ok {
		return domain.ErrNotFound
	}
	newKey := strings.ToLower(u.Username)
	if owner, taken := m.byUn[newKey]; taken && owner != u.ID {
		return domain.ErrUsernameTaken
	}
	if oldKey := strings.ToLower(old.Username); oldKey != newKey {
		delete(m.byUn, oldKey)
		m.byUn[newKey] = u.ID
	}
	m.byID[u.ID] = u
	return nil
}

// ListUsers returns every account, oldest first, for the admin user list.
func (m *MemoryStore) ListUsers(_ context.Context) ([]domain.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.User, 0, len(m.byID))
	for _, u := range m.byID {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].Username < out[j].Username
	})
	return out, nil
}

// CountUserActivity counts each account's rated games and registrations (R1.8).
// A match counts for both sides when both are accounts; a guest side has no id
// to credit (D34). Cancelled registrations still count — the account did
// register, which is the engagement the spam shortlist is looking for.
func (m *MemoryStore) CountUserActivity(_ context.Context) (map[string]domain.UserActivity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]domain.UserActivity{}
	for _, match := range m.matchesByID {
		for _, side := range [2]string{match.A.UserID, match.B.UserID} {
			if side == "" {
				continue
			}
			a := out[side]
			a.Games++
			out[side] = a
		}
	}
	for _, r := range m.regsByID {
		if r.UserID == "" {
			continue
		}
		a := out[r.UserID]
		a.Registrations++
		out[r.UserID] = a
	}
	return out, nil
}

// CreateUserBootstrapping is CreateUser plus the first-admin promotion, under
// the same lock, so the count and the insert cannot be interleaved.
func (m *MemoryStore) CreateUserBootstrapping(_ context.Context, u domain.User, adminIfNone bool) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byEm[u.Email]; ok {
		return domain.User{}, domain.ErrEmailTaken
	}
	key := strings.ToLower(u.Username)
	if _, ok := m.byUn[key]; ok {
		return domain.User{}, domain.ErrUsernameTaken
	}
	if adminIfNone {
		admins := 0
		for _, existing := range m.byID {
			if existing.Role == domain.RoleAdmin {
				admins++
			}
		}
		if admins == 0 {
			u.Role = domain.RoleAdmin
		}
	}
	if u.ID == "" {
		u.ID = newID()
	}
	m.byID[u.ID] = u
	m.byEm[u.Email] = u.ID
	m.byUn[key] = u.ID
	return u, nil
}

func (m *MemoryStore) CountAdmins(_ context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, u := range m.byID {
		if u.Role == domain.RoleAdmin {
			n++
		}
	}
	return n, nil
}

// --- seasons (R2) ---

func (m *MemoryStore) CreateSeason(_ context.Context, s domain.Season) (domain.Season, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.seasonsByName[s.Name]; ok {
		return domain.Season{}, domain.ErrSeasonNameTaken
	}
	if s.ID == "" {
		s.ID = newID()
	}
	s.CreatedAt = now()
	m.seasonsByID[s.ID] = s
	m.seasonsByName[s.Name] = s.ID
	return s, nil
}

func (m *MemoryStore) GetSeason(_ context.Context, id string) (domain.Season, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.seasonsByID[id]
	if !ok {
		return domain.Season{}, domain.ErrNotFound
	}
	return s, nil
}

func (m *MemoryStore) ListSeasons(_ context.Context) ([]domain.Season, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Season, 0, len(m.seasonsByID))
	for _, s := range m.seasonsByID {
		out = append(out, s)
	}
	return out, nil
}

// --- settings (R9.7/D77) ---

func (m *MemoryStore) DefaultSeasonID(_ context.Context) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.defaultSeason, nil
}

func (m *MemoryStore) SetDefaultSeasonID(_ context.Context, seasonID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defaultSeason = seasonID
	return nil
}

// --- events (R2) ---

func (m *MemoryStore) CreateEvent(_ context.Context, e domain.Event) (domain.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.seasonsByID[e.SeasonID]; !ok {
		return domain.Event{}, domain.ErrNotFound
	}
	if e.ID == "" {
		e.ID = newID()
	}
	if e.DeckSize < 1 {
		e.DeckSize = 1 // events are 1G unless told otherwise
	}
	// The join code is unique across events (R2.4) — a share link must never
	// open somebody else's event — so a collision is reported, not stored.
	if m.joinCodeTaken(e.JoinCode, e.ID) {
		return domain.Event{}, domain.ErrJoinCodeTaken
	}
	e.CreatedAt = now()
	e.SeasonName = m.seasonsByID[e.SeasonID].Name
	m.eventsByID[e.ID] = e
	return e, nil
}

// joinCodeTaken reports whether code is already another event's, ignoring the
// event being written (a no-op update of an event does not collide with
// itself). The caller holds the lock.
func (m *MemoryStore) joinCodeTaken(code, selfID string) bool {
	if code == "" {
		return false
	}
	for _, e := range m.eventsByID {
		if e.ID != selfID && e.JoinCode == code {
			return true
		}
	}
	return false
}

func (m *MemoryStore) GetEvent(_ context.Context, id string) (domain.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.eventsByID[id]
	if !ok {
		return domain.Event{}, domain.ErrNotFound
	}
	return e, nil
}

// GetEventByJoinCode resolves an event's share code (R2.4). It scans rather than
// keeping a second index: the code is unique, an event count is small, and one
// less map is one less thing to keep in step.
func (m *MemoryStore) GetEventByJoinCode(_ context.Context, code string) (domain.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, e := range m.eventsByID {
		if e.JoinCode != "" && e.JoinCode == code {
			if s, ok := m.seasonsByID[e.SeasonID]; ok {
				e.SeasonName = s.Name
			}
			return e, nil
		}
	}
	return domain.Event{}, domain.ErrNotFound
}

func (m *MemoryStore) UpdateEvent(_ context.Context, e domain.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.eventsByID[e.ID]
	if !ok {
		return domain.ErrNotFound
	}
	if m.joinCodeTaken(e.JoinCode, e.ID) {
		return domain.ErrJoinCodeTaken
	}
	// An admin may move an event to another season (R2.8); the service refuses
	// that once results exist. Keep the join field in step with the target.
	if s, ok := m.seasonsByID[e.SeasonID]; ok {
		e.SeasonName = s.Name
	}
	e.CreatedAt = old.CreatedAt
	m.eventsByID[e.ID] = e
	return nil
}

// EventHasMatches reports whether any synced result points at this event.
func (m *MemoryStore) EventHasMatches(_ context.Context, eventID string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, match := range m.matchesByID {
		if match.EventID == eventID {
			return true, nil
		}
	}
	return false, nil
}

func (m *MemoryStore) ListEvents(_ context.Context) ([]domain.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Event, 0, len(m.eventsByID))
	for _, e := range m.eventsByID {
		if s, ok := m.seasonsByID[e.SeasonID]; ok {
			e.SeasonName = s.Name
		}
		out = append(out, e)
	}
	return out, nil
}

// ListEventsBySeason is one season's events in date order — the rebuild's outer
// loop (R9.5). The id tiebreak makes the fold reproducible.
func (m *MemoryStore) ListEventsBySeason(_ context.Context, seasonID string) ([]domain.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Event, 0, len(m.eventsByID))
	for _, e := range m.eventsByID {
		if e.SeasonID != seasonID {
			continue
		}
		if s, ok := m.seasonsByID[e.SeasonID]; ok {
			e.SeasonName = s.Name
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.Before(out[j].Date)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// --- registrations (R3) ---

func (m *MemoryStore) CreateRegistration(_ context.Context, r domain.Registration) (domain.Registration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	eu := regKey(r.EventID, r.UserID)
	if _, ok := m.regByEventUser[eu]; ok {
		return domain.Registration{}, domain.ErrAlreadyRegistered
	}
	if _, ok := m.proofCodeOwner[r.ProofCode]; ok {
		return domain.Registration{}, domain.ErrProofCodeTaken
	}
	if r.ID == "" {
		r.ID = newID()
	}
	r.CreatedAt = now()
	m.regsByID[r.ID] = r
	m.regByEventUser[eu] = r.ID
	m.proofCodeOwner[r.ProofCode] = r.ID
	return r, nil
}

func (m *MemoryStore) GetRegistrationByID(_ context.Context, id string) (domain.Registration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.regsByID[id]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	return r, nil
}

func (m *MemoryStore) GetRegistrationByEventUser(_ context.Context, eventID, userID string) (domain.Registration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.regByEventUser[regKey(eventID, userID)]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	return m.regsByID[id], nil
}

func (m *MemoryStore) ListRegistrationsByUser(_ context.Context, userID string) ([]domain.Registration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.Registration{}
	for _, r := range m.regsByID {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *MemoryStore) GetRegistrationByProofCode(_ context.Context, code string) (domain.Registration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.proofCodeOwner[code]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	return m.regsByID[id], nil
}

func (m *MemoryStore) UpdateRegistration(ctx context.Context, r domain.Registration) error {
	return m.writeRegistration(r, nil)
}

// UpdateRegistrationIfStatus is the desk's write (R5.12): the status check and
// the write happen under one lock, so a second desk that read the same row
// cannot overwrite the first.
func (m *MemoryStore) UpdateRegistrationIfStatus(_ context.Context, r domain.Registration, allowed []domain.RegistrationStatus) error {
	return m.writeRegistration(r, allowed)
}

func (m *MemoryStore) writeRegistration(r domain.Registration, allowed []domain.RegistrationStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.regsByID[r.ID]
	if !ok {
		return domain.ErrNotFound
	}
	if allowed != nil && !regStatusAllowed(old.Status, allowed) {
		return domain.ErrRegistrationChanged
	}
	if r.ProofCode != old.ProofCode {
		if _, dup := m.proofCodeOwner[r.ProofCode]; dup {
			return domain.ErrProofCodeTaken
		}
		delete(m.proofCodeOwner, old.ProofCode)
		m.proofCodeOwner[r.ProofCode] = r.ID
	}
	r.CreatedAt = old.CreatedAt
	r.EventID = old.EventID
	r.UserID = old.UserID
	m.regsByID[r.ID] = r
	return nil
}

func regKey(eventID, userID string) string {
	return fmt.Sprintf("%s|%s", eventID, userID)
}

// --- registrations by event (R5 admin queue) ---

func (m *MemoryStore) ListRegistrationsByEvent(_ context.Context, eventID string) ([]domain.Registration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.Registration{}
	for _, r := range m.regsByID {
		if r.EventID == eventID {
			out = append(out, r)
		}
	}
	return out, nil
}

// --- catalog (R7 seed; R4 validation) ---

func (m *MemoryStore) CreatePart(_ context.Context, p domain.BeyPart) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := partKey(p.Type, p.Name)
	if _, ok := m.partByUniq[key]; ok {
		return domain.ErrPartNameTaken
	}
	if p.ID == "" {
		p.ID = newID()
	}
	p.CreatedAt = now()
	m.partsByID[p.ID] = p
	m.partByUniq[key] = p.ID
	return nil
}

func (m *MemoryStore) UpdatePart(_ context.Context, p domain.BeyPart) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.partsByID[p.ID]
	if !ok {
		return domain.ErrNotFound
	}
	if old.Name != p.Name {
		// Renaming would require re-keying the unique index; forbid for MVP.
		p.Name = old.Name
	}
	p.Type = old.Type
	p.CreatedAt = old.CreatedAt
	m.partsByID[p.ID] = p
	return nil
}

func (m *MemoryStore) GetPart(_ context.Context, id string) (domain.BeyPart, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.partsByID[id]
	if !ok {
		return domain.BeyPart{}, domain.ErrNotFound
	}
	return p, nil
}

func (m *MemoryStore) ListParts(_ context.Context) ([]domain.BeyPart, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.BeyPart, 0, len(m.partsByID))
	for _, p := range m.partsByID {
		out = append(out, p)
	}
	rank := func(t domain.PartType) int {
		switch t {
		case domain.PartTypeBlade:
			return 0
		case domain.PartTypeRatchet:
			return 1
		default:
			return 2
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if rank(out[i].Type) != rank(out[j].Type) {
			return rank(out[i].Type) < rank(out[j].Type)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func partKey(t domain.PartType, name string) string {
	return fmt.Sprintf("%s|%s", t, name)
}

// --- beys (R4/R5) ---

func (m *MemoryStore) CreateBey(_ context.Context, b domain.Bey) (domain.Bey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.regsByID[b.RegistrationID]; !ok {
		return domain.Bey{}, domain.ErrNotFound // registration must exist
	}
	if b.ID == "" {
		b.ID = newID()
	}
	b.CreatedAt = now()
	m.beysByID[b.ID] = b
	m.beysByRegID[b.RegistrationID] = append(m.beysByRegID[b.RegistrationID], b.ID)
	return b, nil
}

func (m *MemoryStore) GetBey(_ context.Context, id string) (domain.Bey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.beysByID[id]
	if !ok {
		return domain.Bey{}, domain.ErrNotFound
	}
	return b, nil
}

func (m *MemoryStore) UpdateBey(_ context.Context, b domain.Bey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.beysByID[b.ID]
	if !ok {
		return domain.ErrNotFound
	}
	b.RegistrationID = old.RegistrationID
	b.Source = old.Source
	b.CreatedAt = old.CreatedAt
	m.beysByID[b.ID] = b
	return nil
}

func (m *MemoryStore) DeleteBey(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.beysByID[id]
	if !ok {
		return domain.ErrNotFound
	}
	delete(m.beysByID, id)
	ids := m.beysByRegID[b.RegistrationID]
	for i, x := range ids {
		if x == id {
			ids = append(ids[:i], ids[i+1:]...)
			break
		}
	}
	m.beysByRegID[b.RegistrationID] = ids
	return nil
}

func (m *MemoryStore) ListBeysByRegistration(_ context.Context, registrationID string) ([]domain.Bey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.Bey{}
	for _, id := range m.beysByRegID[registrationID] {
		out = append(out, m.beysByID[id])
	}
	return out, nil
}

// --- deck photo (R4/R5) ---

func (m *MemoryStore) SetRegistrationPhoto(_ context.Context, registrationID string, photo []byte, contentType string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.regsByID[registrationID]; !ok {
		return domain.ErrNotFound
	}
	m.regPhotoByID[registrationID] = regPhoto{data: photo, ct: contentType}
	return nil
}

func (m *MemoryStore) RegistrationPhoto(_ context.Context, registrationID string) ([]byte, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.regPhotoByID[registrationID]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return p.data, p.ct, nil
}

func (m *MemoryStore) RegistrationHasPhoto(_ context.Context, registrationID string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.regPhotoByID[registrationID]
	return ok, nil
}
