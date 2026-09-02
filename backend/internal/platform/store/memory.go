package store

import (
	"context"
	"fmt"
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

	eventsByID map[string]domain.Event

	regsByID       map[string]domain.Registration
	regByEventUser map[string]string // "<eventID>|<userID>" -> registration id
	proofCodeOwner map[string]string // proof code -> registration id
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
	}
}

// --- users (R1) ---

func (m *MemoryStore) CreateUser(_ context.Context, u domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.byEm[u.Email]; ok {
		return domain.ErrEmailTaken
	}
	if _, ok := m.byUn[u.Username]; ok {
		return domain.ErrUsernameTaken
	}
	id := u.ID
	if id == "" {
		id = newID()
	}
	u.ID = id
	m.byID[id] = u
	m.byEm[u.Email] = id
	m.byUn[u.Username] = id
	return nil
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

func (m *MemoryStore) GetUserByUsername(_ context.Context, username string) (domain.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byUn[username]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.byID[id], nil
}

func (m *MemoryStore) UpdateUser(_ context.Context, u domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byID[u.ID]; !ok {
		return domain.ErrNotFound
	}
	m.byID[u.ID] = u
	return nil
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
	if id, ok := m.seasonsByName[s.Name]; ok {
		_ = id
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
	e.CreatedAt = now()
	e.SeasonName = m.seasonsByID[e.SeasonID].Name
	m.eventsByID[e.ID] = e
	return e, nil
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

func (m *MemoryStore) UpdateEvent(_ context.Context, e domain.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.eventsByID[e.ID]
	if !ok {
		return domain.ErrNotFound
	}
	// Season cannot move between seasons; keep the original season join.
	if s, ok := m.seasonsByID[old.SeasonID]; ok {
		e.SeasonName = s.Name
	}
	e.SeasonID = old.SeasonID
	e.CreatedAt = old.CreatedAt
	m.eventsByID[e.ID] = e
	return nil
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

func (m *MemoryStore) UpdateRegistration(_ context.Context, r domain.Registration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.regsByID[r.ID]
	if !ok {
		return domain.ErrNotFound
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
