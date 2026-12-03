// Package store defines persistence abstractions for the backend.
package store

import (
	"context"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Store is the persistence interface used by domain services.
// PostgresStore implements it in postgres.go; MemoryStore is used for tests
// and local development.
type Store interface {
	// Users (R1)
	CreateUser(ctx context.Context, u domain.User) error
	// CreateUserBootstrapping inserts the account and, when adminIfNone is set
	// and no admin exists yet, makes it the admin — as one atomic step (R1.3).
	// Two people registering at the same moment on a fresh club must not both
	// win the first-admin race.
	CreateUserBootstrapping(ctx context.Context, u domain.User, adminIfNone bool) (domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByUsername(ctx context.Context, username string) (domain.User, error)
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	CountAdmins(ctx context.Context) (int, error)
	ListUsers(ctx context.Context) ([]domain.User, error) // admin user administration (R1.6)
	UpdateUser(ctx context.Context, u domain.User) error
	// CountUserActivity reports, per account id, how many rated matches and how
	// many registrations it has (R1.8). Accounts with neither are the
	// never-played shortlist, so this is one read for the whole list rather than
	// a query per row. Ids with no activity are absent from the map.
	CountUserActivity(ctx context.Context) (map[string]domain.UserActivity, error)

	// Seasons (R2)
	CreateSeason(ctx context.Context, s domain.Season) (domain.Season, error)
	GetSeason(ctx context.Context, id string) (domain.Season, error)
	ListSeasons(ctx context.Context) ([]domain.Season, error)

	// Settings (R9.7/D77). One admin preference today: the season the public
	// app treats as current. An empty id means "no pin" — fall back to the
	// date-based season.
	DefaultSeasonID(ctx context.Context) (string, error)
	SetDefaultSeasonID(ctx context.Context, seasonID string) error // "" clears

	// Events (R2)
	CreateEvent(ctx context.Context, e domain.Event) (domain.Event, error) // ErrJoinCodeTaken when the code is another event's
	GetEvent(ctx context.Context, id string) (domain.Event, error)
	// R2.4 — the join code resolves to its event for anybody holding the link,
	// with no account, so the public resolver never needs an id.
	GetEventByJoinCode(ctx context.Context, code string) (domain.Event, error)
	UpdateEvent(ctx context.Context, e domain.Event) error  // ErrJoinCodeTaken when the code is another event's
	ListEvents(ctx context.Context) ([]domain.Event, error) // SeasonName populated
	// EventHasMatches reports whether any synced result is stamped with this
	// event. It gates moving an event to another season (R2.8): once results
	// exist, the season is fixed, because match rows carry the season they
	// were folded into.
	EventHasMatches(ctx context.Context, eventID string) (bool, error)

	// Registrations (R3)
	CreateRegistration(ctx context.Context, r domain.Registration) (domain.Registration, error)
	GetRegistrationByID(ctx context.Context, id string) (domain.Registration, error)
	GetRegistrationByEventUser(ctx context.Context, eventID, userID string) (domain.Registration, error)
	// R3.3/R5.5 — the code the participant shows at the desk resolves to their
	// registration, so the admin never has to find them in the queue.
	GetRegistrationByProofCode(ctx context.Context, code string) (domain.Registration, error)
	ListRegistrationsByUser(ctx context.Context, userID string) ([]domain.Registration, error)
	ListRegistrationsByEvent(ctx context.Context, eventID string) ([]domain.Registration, error) // admin queue (R5)
	UpdateRegistration(ctx context.Context, r domain.Registration) error
	// UpdateRegistrationIfStatus writes the row only while its stored status is
	// still one of allowed (R5.12). Two desks can read the same `registered` row;
	// the second write must not silently undo the first.
	UpdateRegistrationIfStatus(ctx context.Context, r domain.Registration, allowed []domain.RegistrationStatus) error

	// Catalog (R7 seed; R4 part validation)
	CreatePart(ctx context.Context, p domain.BeyPart) error // ErrPartNameTaken when type+name exists
	UpdatePart(ctx context.Context, p domain.BeyPart) error // enable/disable etc.
	GetPart(ctx context.Context, id string) (domain.BeyPart, error)
	ListParts(ctx context.Context) ([]domain.BeyPart, error)

	// Beys (R4/R5) — each bey is a parts-only combination (no photo).
	CreateBey(ctx context.Context, b domain.Bey) (domain.Bey, error)
	GetBey(ctx context.Context, id string) (domain.Bey, error)
	UpdateBey(ctx context.Context, b domain.Bey) error
	DeleteBey(ctx context.Context, id string) error
	ListBeysByRegistration(ctx context.Context, registrationID string) ([]domain.Bey, error)

	// Deck photo (R4/R5) — one photo per registration, covering the whole deck.
	SetRegistrationPhoto(ctx context.Context, registrationID string, photo []byte, contentType string) error
	RegistrationPhoto(ctx context.Context, registrationID string) ([]byte, string, error) // ErrNotFound when absent
	RegistrationHasPhoto(ctx context.Context, registrationID string) (bool, error)

	// Avatar (R11.3) — one image per account, replacing any previous one. It is
	// stored apart from the user row for the same reason the deck photo is
	// stored apart from the registration: scans never drag megabytes along.
	SetUserAvatar(ctx context.Context, userID string, photo []byte, contentType string) error
	UserAvatar(ctx context.Context, userID string) ([]byte, string, error) // ErrNotFound when absent
	HasUserAvatar(ctx context.Context, userID string) (bool, error)        // one player's answer; the board reads them in bulk instead (R9.3)

	// Rank Points & standings (R8/R9), scoped to one season. The matches are the
	// season's source of truth; player_ratings is a cache the rebuild derives
	// from them (D59), and so is each match's stored ±RP.
	GetPlayerRating(ctx context.Context, seasonID, userID string) (domain.PlayerRating, error)       // ErrNotFound when the player has no rated game yet
	ListSeasonRatings(ctx context.Context, seasonID string) ([]domain.PlayerRating, error)           // Username + HasAvatar populated; the leaderboard pool
	RecordMatch(ctx context.Context, m domain.MatchResult) error                                     // ErrMatchExists on a duplicate external id; one match row, atomically
	GetMatchByExternalID(ctx context.Context, source, externalID string) (domain.MatchResult, error) // ErrNotFound when absent
	// RecordMatches records a whole bracket's results in one roundtrip (R10.4).
	// An already-recorded external id is never duplicated: its bracket-owned
	// fields — stage, play order and score — are refreshed (R10.2/D57), which is
	// how a re-sync heals a row written under older rules. The return is how
	// many rows were new. A cross-continent sync of a big bracket would
	// otherwise spend one roundtrip per match and outlive the request timeout.
	RecordMatches(ctx context.Context, matches []domain.MatchResult) (applied int, err error)
	// DeleteMatches removes recorded rows by (source, external id) — one
	// statement — and returns how many existed. The sync uses it when the
	// bracket now says a match was invalid (a scoreless no-show that an older
	// rule had rated), so the result disappears from the replay (R10.4).
	DeleteMatches(ctx context.Context, source string, externalIDs []string) (int, error)
	ListMatchesBySeason(ctx context.Context, seasonID string) ([]domain.MatchResult, error)
	// UpdateMatchOrdering refreshes the bracket-owned facts about an existing
	// match — its stage and play order, when it was recorded, and the round
	// totals on either side (R10.2/D57/R11.2/R8.7). A re-sync uses it to heal
	// rows recorded before any of those were stored; the outcome is untouched.
	UpdateMatchOrdering(ctx context.Context, matchID, stage string, playOrder int64, playedAt time.Time, aPoints, bPoints int) error // ErrNotFound when absent
	// ReplaceSeasonRatings is the rebuild's write (R9.5): the season's rating
	// rows become exactly `ratings`, so a player whose last match was removed
	// leaves the board rather than lingering. Derived state only — nothing else
	// writes player_ratings.
	ReplaceSeasonRatings(ctx context.Context, seasonID string, ratings []domain.PlayerRating) error
	// SetMatchRPDeltas stamps the ±RP each match moved its two sides (R11.2).
	// Written after a rebuild so a profile reads a number instead of replaying.
	SetMatchRPDeltas(ctx context.Context, deltas []domain.MatchDelta) error
	// ListEventsBySeason returns one season's events in date order — the outer
	// loop of the rebuild (R9.5).
	ListEventsBySeason(ctx context.Context, seasonID string) ([]domain.Event, error)

	// Families (R15/D108). A family is a manager plus accepted members; every
	// player has at most one membership, enforced by a unique user id.
	// CreateFamily writes the family and its leader's draft membership together,
	// so a family can never exist without a leader.
	CreateFamily(ctx context.Context, f domain.Family, leader domain.FamilyMember) (domain.Family, error)
	GetFamily(ctx context.Context, id string) (domain.Family, error)
	GetFamilyByManager(ctx context.Context, managerUserID string) (domain.Family, error) // ErrNotFound when none
	GetFamilyByUser(ctx context.Context, userID string) (domain.Family, error)           // any membership, incl. leader
	// ListFamiliesByStatus is the admin review queue. Passing no statuses returns
	// every family, newest submission first.
	ListFamiliesByStatus(ctx context.Context, statuses []domain.FamilyStatus) ([]domain.Family, error)
	UpdateFamily(ctx context.Context, f domain.Family) error
	ListFamilyMembers(ctx context.Context, familyID string) ([]domain.FamilyMember, error)
	GetFamilyMember(ctx context.Context, familyID, userID string) (domain.FamilyMember, error)
	// CreateFamilyInvite replaces the family's live invite in one transaction:
	// any unused, unrevoked invite is revoked first, so at most one link works.
	CreateFamilyInvite(ctx context.Context, inv domain.FamilyInvite) (domain.FamilyInvite, error)
	GetFamilyInviteByHash(ctx context.Context, tokenHash string) (domain.FamilyInvite, error) // ErrNotFound when unknown
	CurrentFamilyInvite(ctx context.Context, familyID string) (domain.FamilyInvite, error)    // ErrNotFound when none live
	// AcceptFamilyInvite consumes the invite atomically and inserts the member.
	// It refuses an invite that is no longer usable, a duplicate membership, and
	// an active family whose pending addition is already awaiting review.
	AcceptFamilyInvite(ctx context.Context, inviteID, userID string, now time.Time) (domain.Family, domain.FamilyMember, error)
	// ApproveFamily activates every member that is still pending and marks the
	// family active. Existing active members are untouched.
	ApproveFamily(ctx context.Context, familyID, note string, now time.Time) (domain.Family, error)
	// RejectFamily sends a pending family back to draft with all members intact;
	// for an update_pending family it removes only the pending additions and
	// returns the family to active. The note is visible to the leader.
	RejectFamily(ctx context.Context, familyID, note string, now time.Time) (domain.Family, error)
	// RemoveFamilyMember deletes one non-leader membership. The status guard is
	// part of the same write so a roster change cannot race a review submission
	// (R15.8).
	RemoveFamilyMember(ctx context.Context, familyID, userID string, allowedStatuses []domain.FamilyStatus) error
	// DisbandFamily deletes a family and frees all of its members.
	DisbandFamily(ctx context.Context, familyID string) error
}
