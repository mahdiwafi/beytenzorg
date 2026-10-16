package store

import (
	"context"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- avatars (R11.3), memory ---

// SetUserAvatar stores (or replaces) one account's avatar. The account has to
// exist: an avatar belongs to somebody.
func (m *MemoryStore) SetUserAvatar(_ context.Context, userID string, photo []byte, contentType string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byID[userID]; !ok {
		return domain.ErrNotFound
	}
	m.avatarByID[userID] = regPhoto{data: photo, ct: contentType}
	return nil
}

// HasUserAvatar answers for one player without reading the image itself.
func (m *MemoryStore) HasUserAvatar(_ context.Context, userID string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.avatarByID[userID]
	return ok, nil
}

func (m *MemoryStore) UserAvatar(_ context.Context, userID string) ([]byte, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.avatarByID[userID]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return a.data, a.ct, nil
}
