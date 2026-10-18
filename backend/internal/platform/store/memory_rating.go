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

// RecordMatch stores one match row — the season's source of truth (R9.1). A
// duplicate (source, external id) is rejected, so a re-sync cannot double-count
// a game; the ratings that follow from the row belong to the rebuild (R9.5).
func (m *MemoryStore) RecordMatch(_ context.Context, match domain.MatchResult) error {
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
	return nil
}

// ReplaceSeasonRatings makes the season's rating rows exactly `ratings` (R9.5).
func (m *MemoryStore) ReplaceSeasonRatings(_ context.Context, seasonID string, ratings []domain.PlayerRating) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, r := range m.ratingsByKey {
		if r.SeasonID == seasonID {
			delete(m.ratingsByKey, k)
		}
	}
	for _, r := range ratings {
		r.Username, r.HasAvatar = "", false // read-only join fields; never persisted
		m.ratingsByKey[ratingKey(r.SeasonID, r.UserID)] = r
	}
	return nil
}

// SetMatchRPDeltas stamps the ±RP each match moved its two sides (R11.2).
func (m *MemoryStore) SetMatchRPDeltas(_ context.Context, deltas []domain.MatchDelta) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range deltas {
		match, ok := m.matchesByID[d.MatchID]
		if !ok {
			continue // a delta for a match that is gone is nothing to stamp
		}
		match.ARPDelta, match.BRPDelta = d.A, d.B
		m.matchesByID[d.MatchID] = match
	}
	return nil
}

// UpdateMatchOrdering refreshes an existing match's stage and play order
// (R10.2/D57). The result itself is never touched.
func (m *MemoryStore) UpdateMatchOrdering(_ context.Context, matchID, stage string, playOrder int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	match, ok := m.matchesByID[matchID]
	if !ok {
		return domain.ErrNotFound
	}
	match.Stage, match.PlayOrder = stage, playOrder
	m.matchesByID[matchID] = match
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
	// Event, then stage, then descending play order within it — the order the
	// rebuild folds by, and stable so two reads never disagree (R9.5/D57).
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.EventID != b.EventID {
			return a.EventID < b.EventID
		}
		if sa, sb := domain.StageRank(a.Stage), domain.StageRank(b.Stage); sa != sb {
			return sa > sb
		}
		if a.PlayOrder != b.PlayOrder {
			return a.PlayOrder > b.PlayOrder
		}
		return a.ID < b.ID
	})
	return out, nil
}
