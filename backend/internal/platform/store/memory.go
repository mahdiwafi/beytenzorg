package store

import (
	"context"
	"sync"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// MemoryStore is an in-memory Store for tests and single-node dev.
type MemoryStore struct {
	mu    sync.RWMutex
	byID  map[string]domain.User
	byEm  map[string]string // email -> id
	byUn  map[string]string // username -> id
	next  int
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID: map[string]domain.User{},
		byEm: map[string]string{},
		byUn: map[string]string{},
	}
}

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
