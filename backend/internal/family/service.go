// Package family implements SPEC R15/D108: one manager can act for a small set
// of existing accounts without sharing their session. Members keep their own
// identity; the family is an authorization relationship reviewed by an admin.
package family

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// InviteTTL is the fixed life of a family link (R15.2).
const InviteTTL = 24 * time.Hour

type Service struct {
	st  store.Store
	now func() time.Time
}

func NewService(st store.Store) *Service {
	return &Service{st: st, now: time.Now}
}

// MemberView is one account in the manager's family.
type MemberView struct {
	UserID   string     `json:"user_id"`
	Username string     `json:"username"`
	IsLeader bool       `json:"is_leader"`
	Active   bool       `json:"active"`
	JoinedAt time.Time  `json:"joined_at"`
	ActiveAt *time.Time `json:"active_at,omitempty"`
}

// View is the family as one user sees it. The manager gets the action flags;
// a member sees the same name and roster with every flag false.
type View struct {
	Family          domain.Family
	Name            string
	LeaderUsername  string
	IsManager       bool
	Members         []MemberView
	InviteExpiresAt *time.Time
	CanInvite       bool
	CanSubmit       bool
	CanSubmitUpdate bool
	CanCancel       bool
	PendingCount    int
	ActiveCount     int
}

// InvitePreview is what the invite page can safely show before acceptance.
// The token is in the URL; this payload names the family and leader only.
type InvitePreview struct {
	FamilyName     string
	LeaderUsername string
	ExpiresAt      time.Time
}

func familyName(leader string) string { return leader + "'s Family" }

// DisplayName is computed from the leader's current username (R15.1). The API
// also returns the leader separately so the client can render the Indonesian
// form without storing a second name in the database.
func DisplayName(leader string) string { return familyName(leader) }

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func newToken() (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, hashToken(raw), nil
}

// Create makes the caller the leader of a draft family (R15.1). A player who
// already belongs to any family is refused by the store's unique membership.
func (s *Service) Create(ctx context.Context, userID string) (View, error) {
	if _, err := s.enabledUser(ctx, userID); err != nil {
		return View{}, err
	}
	if _, err := s.st.GetFamilyByUser(ctx, userID); err == nil {
		return View{}, domain.ErrAlreadyInFamily
	} else if !errors.Is(err, domain.ErrNotFound) {
		return View{}, err
	}
	f, err := s.st.CreateFamily(ctx, domain.Family{
		ID: id.New(), ManagerUserID: userID, Status: domain.FamilyStatusDraft,
	}, domain.FamilyMember{UserID: userID, JoinedAt: s.now().UTC()})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, f, true)
}

// Current returns the caller's family (or ErrNotFound). A member gets the
// roster but no manager controls.
func (s *Service) Current(ctx context.Context, userID string) (View, error) {
	f, err := s.st.GetFamilyByUser(ctx, userID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, f, f.ManagerUserID == userID)
}

// GenerateInvite returns the raw link token exactly once. Only its hash is
// stored, and the store retires any previous unused link in the same write.
func (s *Service) GenerateInvite(ctx context.Context, managerID string) (raw string, expires time.Time, err error) {
	f, err := s.managerFamily(ctx, managerID)
	if err != nil {
		return "", time.Time{}, err
	}
	switch f.Status {
	case domain.FamilyStatusDraft, domain.FamilyStatusRejected, domain.FamilyStatusActive:
	default:
		return "", time.Time{}, domain.ErrFamilyPending
	}
	raw, hash, err := newToken()
	if err != nil {
		return "", time.Time{}, err
	}
	now := s.now().UTC()
	expires = now.Add(InviteTTL)
	_, err = s.st.CreateFamilyInvite(ctx, domain.FamilyInvite{
		ID: id.New(), FamilyID: f.ID, TokenHash: hash, CreatedAt: now, ExpiresAt: expires,
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return raw, expires, nil
}

// PreviewInvite validates a link without consuming it. Used/expired/revoked
// links answer with their own error so the page can say what happened.
func (s *Service) PreviewInvite(ctx context.Context, token string) (InvitePreview, error) {
	inv, f, err := s.inviteState(ctx, token)
	if err != nil {
		return InvitePreview{}, err
	}
	if err := acceptState(f, inv, s.now()); err != nil {
		return InvitePreview{}, err
	}
	leader, err := s.st.GetUserByID(ctx, f.ManagerUserID)
	if err != nil {
		return InvitePreview{}, err
	}
	return InvitePreview{
		FamilyName: DisplayName(leader.Username), LeaderUsername: leader.Username,
		ExpiresAt: inv.ExpiresAt,
	}, nil
}

// AcceptInvite consumes a valid link for the signed-in account (R15.3). The
// account sees its identity and the warning in the UI before this call; every
// refusal leaves the invite untouched, and only the store's atomic acceptance
// sets used_at.
func (s *Service) AcceptInvite(ctx context.Context, userID, token string) (View, error) {
	u, err := s.enabledUser(ctx, userID)
	if err != nil {
		return View{}, err
	}
	inv, f, err := s.inviteState(ctx, token)
	if err != nil {
		return View{}, err
	}
	if f.ManagerUserID == u.ID {
		return View{}, domain.ErrFamilyLeader
	}
	if err := acceptState(f, inv, s.now()); err != nil {
		return View{}, err
	}
	f, _, err = s.st.AcceptFamilyInvite(ctx, inv.ID, userID, s.now().UTC())
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, f, false)
}

func (s *Service) inviteState(ctx context.Context, token string) (domain.FamilyInvite, domain.Family, error) {
	inv, err := s.st.GetFamilyInviteByHash(ctx, hashToken(token))
	if err != nil {
		return domain.FamilyInvite{}, domain.Family{}, err
	}
	f, err := s.st.GetFamily(ctx, inv.FamilyID)
	if err != nil {
		return domain.FamilyInvite{}, domain.Family{}, err
	}
	return inv, f, nil
}

func acceptState(f domain.Family, inv domain.FamilyInvite, now time.Time) error {
	if inv.UsedAt != nil {
		return domain.ErrInviteUsed
	}
	if inv.RevokedAt != nil {
		return domain.ErrInviteRevoked
	}
	if !now.Before(inv.ExpiresAt) {
		return domain.ErrInviteExpired
	}
	switch f.Status {
	case domain.FamilyStatusDraft, domain.FamilyStatusRejected, domain.FamilyStatusActive:
		return nil
	default:
		return domain.ErrFamilyPending
	}
}

// Submit sends a draft/rejected family to the admin as one review (R15.4).
func (s *Service) Submit(ctx context.Context, managerID string) (View, error) {
	f, err := s.managerFamily(ctx, managerID)
	if err != nil {
		return View{}, err
	}
	if f.Status != domain.FamilyStatusDraft && f.Status != domain.FamilyStatusRejected {
		return View{}, domain.ErrFamilyNotDraft
	}
	members, err := s.st.ListFamilyMembers(ctx, f.ID)
	if err != nil {
		return View{}, err
	}
	if len(members) < 2 {
		return View{}, domain.ErrFamilyNeedsMember
	}
	now := s.now().UTC()
	f.Status = domain.FamilyStatusPendingReview
	f.SubmittedAt = &now
	if err := s.st.UpdateFamily(ctx, f); err != nil {
		return View{}, err
	}
	return s.view(ctx, f, true)
}

// SubmitUpdate sends pending additions to the admin while the already-active
// members stay active (R15.5).
func (s *Service) SubmitUpdate(ctx context.Context, managerID string) (View, error) {
	f, err := s.managerFamily(ctx, managerID)
	if err != nil {
		return View{}, err
	}
	if f.Status != domain.FamilyStatusActive {
		return View{}, domain.ErrFamilyNotActive
	}
	members, err := s.st.ListFamilyMembers(ctx, f.ID)
	if err != nil {
		return View{}, err
	}
	pending := 0
	for _, m := range members {
		if !m.Active() {
			pending++
		}
	}
	if pending == 0 {
		return View{}, domain.ErrFamilyUpdateEmpty
	}
	now := s.now().UTC()
	f.Status = domain.FamilyStatusUpdatePending
	f.SubmittedAt = &now
	if err := s.st.UpdateFamily(ctx, f); err != nil {
		return View{}, err
	}
	return s.view(ctx, f, true)
}

// Disband deletes only a draft/rejected family. An active family's members are
// live identities on the board, so removal is an admin decision.
func (s *Service) Disband(ctx context.Context, managerID string) error {
	f, err := s.managerFamily(ctx, managerID)
	if err != nil {
		return err
	}
	if f.Status != domain.FamilyStatusDraft && f.Status != domain.FamilyStatusRejected {
		return domain.ErrFamilyNotDraft
	}
	return s.st.DisbandFamily(ctx, f.ID)
}

// editableFamilyStatuses are the states in which a roster can change without
// invalidating an in-flight admin review (R15.8).
var editableFamilyStatuses = []domain.FamilyStatus{
	domain.FamilyStatusDraft, domain.FamilyStatusRejected, domain.FamilyStatusActive,
}

// Leave ends the caller's own membership (R15.8). A non-leader leaves only
// themselves; the leader leaves by disbanding the family for everyone, which
// also withdraws any pending review. Returns whether the family was disbanded.
func (s *Service) Leave(ctx context.Context, userID string) (bool, error) {
	if _, err := s.enabledUser(ctx, userID); err != nil {
		return false, err
	}
	f, err := s.st.GetFamilyByUser(ctx, userID)
	if err != nil {
		return false, err
	}
	if f.ManagerUserID == userID {
		return true, s.st.DisbandFamily(ctx, f.ID)
	}
	return false, s.st.RemoveFamilyMember(ctx, f.ID, userID, editableFamilyStatuses)
}

// RemoveMember lets the manager remove one non-leader member (R15.8). This is
// an access change, not a privilege grant, so it needs no admin review; the
// store still enforces the review lock atomically.
func (s *Service) RemoveMember(ctx context.Context, managerID, memberID string) (View, error) {
	f, err := s.managerFamily(ctx, managerID)
	if err != nil {
		return View{}, err
	}
	if managerID == memberID {
		return View{}, domain.ErrFamilyLeaderRemove
	}
	if err := s.st.RemoveFamilyMember(ctx, f.ID, memberID, editableFamilyStatuses); err != nil {
		return View{}, err
	}
	return s.view(ctx, f, true)
}

// IsActiveManagerOf is the registration service's authorization check: the
// caller manages a live family and the target member is active in it. A manager
// may also act for itself through the ordinary owner path.
func (s *Service) IsActiveManagerOf(ctx context.Context, managerID, memberID string) (bool, error) {
	if managerID == "" || memberID == "" {
		return false, nil
	}
	if u, err := s.st.GetUserByID(ctx, managerID); err != nil || u.DisabledAt != nil {
		return false, nil
	}
	f, err := s.st.GetFamilyByManager(ctx, managerID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if f.Status != domain.FamilyStatusActive && f.Status != domain.FamilyStatusUpdatePending {
		return false, nil
	}
	m, err := s.st.GetFamilyMember(ctx, f.ID, memberID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.Active(), nil
}

// IsManager returns whether the caller manages the account's family (used by
// the UI to decide whether the Family card is an action surface).
func (s *Service) IsManager(ctx context.Context, managerID string) bool {
	f, err := s.st.GetFamilyByManager(ctx, managerID)
	return err == nil && (f.Status == domain.FamilyStatusActive || f.Status == domain.FamilyStatusUpdatePending)
}

// ListReview is the admin queue. No method here approves or rejects more than
// one family; the caller must name the family in each request (R15.4).
func (s *Service) ListReview(ctx context.Context) ([]View, error) {
	fams, err := s.st.ListFamiliesByStatus(ctx, []domain.FamilyStatus{
		domain.FamilyStatusPendingReview, domain.FamilyStatusUpdatePending,
	})
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(fams))
	for _, f := range fams {
		v, err := s.view(ctx, f, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Approve activates every pending member of one family at once.
func (s *Service) Approve(ctx context.Context, familyID, note string) (View, error) {
	f, err := s.st.ApproveFamily(ctx, familyID, note, s.now().UTC())
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, f, false)
}

// Reject either returns a pending family to draft (members intact) or removes
// only the post-approval additions.
func (s *Service) Reject(ctx context.Context, familyID, note string) (View, error) {
	f, err := s.st.RejectFamily(ctx, familyID, note, s.now().UTC())
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, f, false)
}

// Review returns one family for the admin detail/card.
func (s *Service) Review(ctx context.Context, familyID string) (View, error) {
	f, err := s.st.GetFamily(ctx, familyID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, f, false)
}

func (s *Service) managerFamily(ctx context.Context, managerID string) (domain.Family, error) {
	if _, err := s.enabledUser(ctx, managerID); err != nil {
		return domain.Family{}, err
	}
	f, err := s.st.GetFamilyByManager(ctx, managerID)
	if err != nil {
		return domain.Family{}, err
	}
	return f, nil
}

func (s *Service) enabledUser(ctx context.Context, userID string) (domain.User, error) {
	u, err := s.st.GetUserByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if u.DisabledAt != nil {
		return domain.User{}, domain.ErrAccountDisabled
	}
	return u, nil
}

func (s *Service) view(ctx context.Context, f domain.Family, isManager bool) (View, error) {
	leader, err := s.st.GetUserByID(ctx, f.ManagerUserID)
	if err != nil {
		return View{}, err
	}
	members, err := s.st.ListFamilyMembers(ctx, f.ID)
	if err != nil {
		return View{}, err
	}
	views := make([]MemberView, 0, len(members))
	pending, active := 0, 0
	for _, m := range members {
		u, err := s.st.GetUserByID(ctx, m.UserID)
		if err != nil {
			continue
		}
		mv := MemberView{
			UserID: m.UserID, Username: u.Username, IsLeader: m.UserID == f.ManagerUserID,
			Active: m.Active(), JoinedAt: m.JoinedAt, ActiveAt: m.ActiveAt,
		}
		if m.Active() {
			active++
		} else {
			pending++
		}
		views = append(views, mv)
	}
	v := View{
		Family: f, Name: DisplayName(leader.Username), LeaderUsername: leader.Username,
		IsManager: isManager, Members: views, PendingCount: pending, ActiveCount: active,
	}
	if isManager {
		switch f.Status {
		case domain.FamilyStatusDraft, domain.FamilyStatusRejected:
			v.CanInvite = true
			v.CanSubmit = len(members) >= 2
			v.CanCancel = true
		case domain.FamilyStatusActive:
			v.CanInvite = true
			v.CanSubmitUpdate = pending > 0
		}
	}
	if inv, err := s.st.CurrentFamilyInvite(ctx, f.ID); err == nil {
		v.InviteExpiresAt = &inv.ExpiresAt
	}
	return v, nil
}
