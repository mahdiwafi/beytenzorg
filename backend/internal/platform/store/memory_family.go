package store

import (
	"context"
	"sort"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// --- families (R15/D108) ---

func (m *MemoryStore) CreateFamily(_ context.Context, f domain.Family, leader domain.FamilyMember) (domain.Family, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.familyByMember[leader.UserID]; ok {
		return domain.Family{}, domain.ErrAlreadyInFamily
	}
	if _, ok := m.familyByManager[f.ManagerUserID]; ok {
		return domain.Family{}, domain.ErrAlreadyFamilyManager
	}
	if f.ID == "" {
		f.ID = newID()
	}
	f.CreatedAt = now()
	leader.FamilyID = f.ID
	if leader.JoinedAt.IsZero() {
		leader.JoinedAt = f.CreatedAt
	}
	m.familiesByID[f.ID] = f
	m.familyByManager[f.ManagerUserID] = f.ID
	m.familyByMember[leader.UserID] = f.ID
	m.familyMembers[f.ID] = []domain.FamilyMember{leader}
	return f, nil
}

func (m *MemoryStore) GetFamily(_ context.Context, id string) (domain.Family, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.familiesByID[id]
	if !ok {
		return domain.Family{}, domain.ErrNotFound
	}
	return f, nil
}

func (m *MemoryStore) GetFamilyByManager(_ context.Context, managerUserID string) (domain.Family, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.familyByManager[managerUserID]
	if !ok {
		return domain.Family{}, domain.ErrNotFound
	}
	return m.familiesByID[id], nil
}

func (m *MemoryStore) GetFamilyByUser(_ context.Context, userID string) (domain.Family, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.familyByMember[userID]
	if !ok {
		return domain.Family{}, domain.ErrNotFound
	}
	return m.familiesByID[id], nil
}

func (m *MemoryStore) ListFamiliesByStatus(_ context.Context, statuses []domain.FamilyStatus) ([]domain.Family, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	want := map[domain.FamilyStatus]bool{}
	for _, s := range statuses {
		want[s] = true
	}
	out := []domain.Family{}
	for _, f := range m.familiesByID {
		if len(want) > 0 && !want[f.Status] {
			continue
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		ti, tj := out[i].CreatedAt, out[j].CreatedAt
		if out[i].SubmittedAt != nil {
			ti = *out[i].SubmittedAt
		}
		if out[j].SubmittedAt != nil {
			tj = *out[j].SubmittedAt
		}
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) UpdateFamily(_ context.Context, f domain.Family) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.familiesByID[f.ID]; !ok {
		return domain.ErrNotFound
	}
	m.familiesByID[f.ID] = f
	return nil
}

func (m *MemoryStore) ListFamilyMembers(_ context.Context, familyID string) ([]domain.FamilyMember, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.familiesByID[familyID]; !ok {
		return nil, domain.ErrNotFound
	}
	out := append([]domain.FamilyMember(nil), m.familyMembers[familyID]...)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].JoinedAt.Equal(out[j].JoinedAt) {
			return out[i].JoinedAt.Before(out[j].JoinedAt)
		}
		return out[i].UserID < out[j].UserID
	})
	return out, nil
}

func (m *MemoryStore) GetFamilyMember(_ context.Context, familyID, userID string) (domain.FamilyMember, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, mem := range m.familyMembers[familyID] {
		if mem.UserID == userID {
			return mem, nil
		}
	}
	return domain.FamilyMember{}, domain.ErrNotFound
}

func (m *MemoryStore) CreateFamilyInvite(_ context.Context, inv domain.FamilyInvite) (domain.FamilyInvite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.familiesByID[inv.FamilyID]; !ok {
		return domain.FamilyInvite{}, domain.ErrNotFound
	}
	// A family has one link at a time: retiring the old unused invite is what
	// makes "generate another link" safe without leaving two usable tokens.
	for id, old := range m.familyInvitesByID {
		if old.FamilyID == inv.FamilyID && old.UsedAt == nil && old.RevokedAt == nil {
			rev := now()
			old.RevokedAt = &rev
			m.familyInvitesByID[id] = old
		}
	}
	if inv.ID == "" {
		inv.ID = newID()
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = now()
	}
	m.familyInvitesByID[inv.ID] = inv
	m.familyInviteByHash[inv.TokenHash] = inv.ID
	return inv, nil
}

func (m *MemoryStore) GetFamilyInviteByHash(_ context.Context, tokenHash string) (domain.FamilyInvite, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.familyInviteByHash[tokenHash]
	if !ok {
		return domain.FamilyInvite{}, domain.ErrNotFound
	}
	return m.familyInvitesByID[id], nil
}

func (m *MemoryStore) CurrentFamilyInvite(_ context.Context, familyID string) (domain.FamilyInvite, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := time.Now().UTC()
	for _, inv := range m.familyInvitesByID {
		if inv.FamilyID == familyID && inv.UsedAt == nil && inv.RevokedAt == nil && now.Before(inv.ExpiresAt) {
			return inv, nil
		}
	}
	return domain.FamilyInvite{}, domain.ErrNotFound
}

func (m *MemoryStore) AcceptFamilyInvite(_ context.Context, inviteID, userID string, at time.Time) (domain.Family, domain.FamilyMember, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.familyInvitesByID[inviteID]
	if !ok {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrNotFound
	}
	if inv.UsedAt != nil {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrInviteUsed
	}
	if inv.RevokedAt != nil {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrInviteRevoked
	}
	if !at.Before(inv.ExpiresAt) {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrInviteExpired
	}
	f, ok := m.familiesByID[inv.FamilyID]
	if !ok {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrNotFound
	}
	switch f.Status {
	case domain.FamilyStatusDraft, domain.FamilyStatusRejected, domain.FamilyStatusActive:
	default:
		return domain.Family{}, domain.FamilyMember{}, domain.ErrFamilyPending
	}
	if _, taken := m.familyByMember[userID]; taken {
		return domain.Family{}, domain.FamilyMember{}, domain.ErrAlreadyInFamily
	}
	mem := domain.FamilyMember{FamilyID: f.ID, UserID: userID, JoinedAt: at.UTC()}
	m.familyMembers[f.ID] = append(m.familyMembers[f.ID], mem)
	m.familyByMember[userID] = f.ID
	used := at.UTC()
	inv.UsedAt = &used
	m.familyInvitesByID[inv.ID] = inv
	// The family stays active while additions wait: R15.5 lets the leader invite
	// and accept several members one at a time before submitting a single
	// family update. SubmitUpdate is what moves it to update_pending.
	return f, mem, nil
}

func (m *MemoryStore) ApproveFamily(_ context.Context, familyID, note string, at time.Time) (domain.Family, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.familiesByID[familyID]
	if !ok {
		return domain.Family{}, domain.ErrNotFound
	}
	if f.Status != domain.FamilyStatusPendingReview && f.Status != domain.FamilyStatusUpdatePending {
		return domain.Family{}, domain.ErrFamilyNotActive
	}
	activeAt := at.UTC()
	mems := m.familyMembers[familyID]
	for i := range mems {
		if mems[i].ActiveAt == nil {
			mems[i].ActiveAt = &activeAt
		}
	}
	m.familyMembers[familyID] = mems
	f.Status = domain.FamilyStatusActive
	f.AdminNote = note
	f.ReviewedAt = &activeAt
	m.familiesByID[familyID] = f
	return f, nil
}

func (m *MemoryStore) RejectFamily(_ context.Context, familyID, note string, at time.Time) (domain.Family, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.familiesByID[familyID]
	if !ok {
		return domain.Family{}, domain.ErrNotFound
	}
	reviewed := at.UTC()
	switch f.Status {
	case domain.FamilyStatusPendingReview:
		f.Status = domain.FamilyStatusRejected
		f.AdminNote = note
		f.ReviewedAt = &reviewed
	case domain.FamilyStatusUpdatePending:
		kept := []domain.FamilyMember{}
		for _, mem := range m.familyMembers[familyID] {
			if mem.ActiveAt == nil {
				delete(m.familyByMember, mem.UserID)
				continue
			}
			kept = append(kept, mem)
		}
		m.familyMembers[familyID] = kept
		f.Status = domain.FamilyStatusActive
		f.AdminNote = note
		f.ReviewedAt = &reviewed
	default:
		return domain.Family{}, domain.ErrFamilyNotActive
	}
	m.familiesByID[familyID] = f
	return f, nil
}

func (m *MemoryStore) RemoveFamilyMember(_ context.Context, familyID, userID string, allowedStatuses []domain.FamilyStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.familiesByID[familyID]
	if !ok {
		return domain.ErrNotFound
	}
	if f.ManagerUserID == userID {
		return domain.ErrFamilyLeaderRemove
	}
	if !statusAllowed(f.Status, allowedStatuses) {
		return domain.ErrFamilyReviewLocked
	}
	mems := m.familyMembers[familyID]
	found := false
	kept := mems[:0]
	for _, mem := range mems {
		if mem.UserID == userID {
			found = true
			continue
		}
		kept = append(kept, mem)
	}
	if !found {
		return domain.ErrNotFound
	}
	m.familyMembers[familyID] = kept
	delete(m.familyByMember, userID)
	return nil
}

// regStatusAllowed is the registration twin of statusAllowed (R5.12).
func regStatusAllowed(status domain.RegistrationStatus, allowed []domain.RegistrationStatus) bool {
	for _, a := range allowed {
		if a == status {
			return true
		}
	}
	return false
}

func statusAllowed(status domain.FamilyStatus, allowed []domain.FamilyStatus) bool {
	for _, s := range allowed {
		if s == status {
			return true
		}
	}
	return false
}

func (m *MemoryStore) DisbandFamily(_ context.Context, familyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.familiesByID[familyID]
	if !ok {
		return domain.ErrNotFound
	}
	delete(m.familyByManager, f.ManagerUserID)
	for _, mem := range m.familyMembers[familyID] {
		delete(m.familyByMember, mem.UserID)
	}
	delete(m.familyMembers, familyID)
	for id, inv := range m.familyInvitesByID {
		if inv.FamilyID == familyID {
			delete(m.familyInviteByHash, inv.TokenHash)
			delete(m.familyInvitesByID, id)
		}
	}
	delete(m.familiesByID, familyID)
	return nil
}
