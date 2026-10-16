package store

import (
	"context"
	"sort"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- rank points & standings (R8/R9), memory ---

func ratingKey(seasonID, userID string) string {
	return seasonID + "|" + userID
}

func matchExtKey(source, externalID string) string {
	return source + "|" + externalID
}

func (m *MemoryStore) GetPlayerRating(_ context.Context, seasonID, userID string) (domain.PlayerRating, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.ratingsByKey[ratingKey(seasonID, userID)]
	if !ok {
		return domain.PlayerRating{}, domain.ErrNotFound
	}
	return m.withJoins(r), nil
}

func (m *MemoryStore) ListSeasonRatings(_ context.Context, seasonID string) ([]domain.PlayerRating, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.PlayerRating{}
	for _, r := range m.ratingsByKey {
		if r.SeasonID == seasonID {
			out = append(out, m.withJoins(r))
		}
	}
	// Deterministic order; the leaderboard re-sorts by rating anyway.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rating != out[j].Rating {
			return out[i].Rating > out[j].Rating
		}
		return out[i].UserID < out[j].UserID
	})
	return out, nil
}

// withJoins fills the read-only join fields — the username and whether an
// avatar exists. Callers hold the lock.
func (m *MemoryStore) withJoins(r domain.PlayerRating) domain.PlayerRating {
	if u, ok := m.byID[r.UserID]; ok {
		r.Username = u.Username
	}
	_, r.HasAvatar = m.avatarByID[r.UserID]
	return r
}

// RecordMatch stores a match and the season ratings it produced. The match is
// the guard: a duplicate (source, external id) is rejected before any rating is
// written, so both land together or neither does.
func (m *MemoryStore) RecordMatch(_ context.Context, match domain.MatchResult, ratings []domain.PlayerRating) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if match.ExternalID != "" {
		if _, ok := m.matchByExt[matchExtKey(match.Source, match.ExternalID)]; ok {
			return domain.ErrMatchExists
		}
	}
	if match.ID == "" {
		match.ID = newID()
	}
	if match.CreatedAt.IsZero() {
		match.CreatedAt = now()
	}
	m.matchesByID[match.ID] = match
	if match.ExternalID != "" {
		m.matchByExt[matchExtKey(match.Source, match.ExternalID)] = match.ID
	}
	for _, r := range ratings {
		r.Username, r.HasAvatar = "", false // read-only join fields; never persisted
		m.ratingsByKey[ratingKey(r.SeasonID, r.UserID)] = r
	}
	return nil
}

func (m *MemoryStore) GetMatchByExternalID(_ context.Context, source, externalID string) (domain.MatchResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if externalID == "" {
		return domain.MatchResult{}, domain.ErrNotFound
	}
	id, ok := m.matchByExt[matchExtKey(source, externalID)]
	if !ok {
		return domain.MatchResult{}, domain.ErrNotFound
	}
	return m.matchesByID[id], nil
}

func (m *MemoryStore) ListMatchesBySeason(_ context.Context, seasonID string) ([]domain.MatchResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.MatchResult{}
	for _, match := range m.matchesByID {
		if match.SeasonID == seasonID {
			out = append(out, match)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}
