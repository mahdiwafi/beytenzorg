package domain

import (
	"errors"
	"time"
)

// FamilyStatus is the review lifecycle of a family (R15/D108). A draft is
// still being assembled; pending_review is waiting for a superadmin; active is
// usable by the manager; update_pending has additions waiting for review while
// its existing members stay active; rejected is a draft the admin sent back.
type FamilyStatus string

const (
	FamilyStatusDraft         FamilyStatus = "draft"
	FamilyStatusPendingReview FamilyStatus = "pending_review"
	FamilyStatusActive        FamilyStatus = "active"
	FamilyStatusUpdatePending FamilyStatus = "update_pending"
	FamilyStatusRejected      FamilyStatus = "rejected"
)

// Family is one manager's household group. It stores no display name: the
// family is named after its leader's current username (R15.1), so a rename
// cannot leave a stale name behind.
type Family struct {
	ID            string
	ManagerUserID string
	Status        FamilyStatus
	AdminNote     string
	CreatedAt     time.Time
	SubmittedAt   *time.Time
	ReviewedAt    *time.Time
}

// FamilyMember is one accepted account in a family. ActiveAt is nil until the
// family (or a later addition) is approved; a pending member has no manager
// powers yet (R15.5).
type FamilyMember struct {
	FamilyID string
	UserID   string
	JoinedAt time.Time
	ActiveAt *time.Time
}

// Active reports whether the manager may act for this member.
func (m FamilyMember) Active() bool { return m.ActiveAt != nil }

// FamilyInvite is a single-use family link. Only the SHA-256 hash of the raw
// token is stored, never the token itself (R15.2). RevokedAt is set when the
// leader generates a newer link; UsedAt only when an acceptance succeeds.
type FamilyInvite struct {
	ID        string
	FamilyID  string
	TokenHash string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
	RevokedAt *time.Time
}

// UsableAt reports whether the invite can still be accepted at the given time.
// Invalid attempts never set UsedAt, so they leave the token reusable where it
// still meets this rule.
func (i FamilyInvite) UsableAt(t time.Time) bool {
	return i.UsedAt == nil && i.RevokedAt == nil && t.Before(i.ExpiresAt)
}

// Sentinel errors for families. The API maps each to a status that lets the
// invite/manager screen explain what state the family is in.
var (
	ErrAlreadyInFamily      = errors.New("this account already belongs to a family")
	ErrAlreadyFamilyManager = errors.New("this account already manages a family")
	ErrFamilyNotDraft       = errors.New("the family can no longer be changed in its current state")
	ErrFamilyNotActive      = errors.New("the family is not active yet")
	ErrFamilyNeedsMember    = errors.New("confirm at least one other member before submitting the family")
	ErrFamilyUpdateEmpty    = errors.New("there are no pending family members to submit")
	ErrFamilyPending        = errors.New("the family is already waiting for admin review")
	ErrFamilyLeader         = errors.New("the family leader cannot join as a member")
	ErrFamilyMemberInactive = errors.New("that family member is not active yet")
	ErrFamilyManagerOnly    = errors.New("only the family manager can do that")
	ErrFamilyReviewLocked   = errors.New("the family is waiting for admin review; try again after the review")
	ErrFamilyLeaderRemove   = errors.New("the leader cannot be removed from their own family")
	ErrInviteUnavailable    = errors.New("this family invite is invalid, expired or already used")
	ErrInviteExpired        = errors.New("this family invite has expired")
	ErrInviteUsed           = errors.New("this family invite has already been used")
	ErrInviteRevoked        = errors.New("this family invite has been replaced by a newer link")
	ErrNotCancellable       = errors.New("only an unconfirmed registration can be cancelled")
)
