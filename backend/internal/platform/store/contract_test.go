package store_test

// The two stores must agree. Every other test in this repo drives the
// MemoryStore, so a Postgres query could be wrong — a missing WHERE, an
// ON CONFLICT without its index, a cascade nobody declared — and stay green.
// This file is the shared contract: one set of behaviours, run against the
// memory store always and against Postgres when TEST_DATABASE_URL points at a
// scratch database (never production):
//
//	TEST_DATABASE_URL=postgres://…/beytenzorg_test go test ./internal/platform/store/
//
// or, with Docker running, `./infra/test-postgres.sh` boots a throwaway
// database and runs the same suite against it.
//
// The Postgres half creates its own rows with unique ids and never assumes the
// table is empty, so it is safe to run against a database that already has data
// as long as it is not the live one.

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

func TestMemoryStoreContract(t *testing.T) {
	runContract(t, func(t *testing.T) store.Store { return store.NewMemoryStore() })
}

func TestPostgresStoreContract(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if strings.TrimSpace(url) == "" {
		t.Skip("set TEST_DATABASE_URL to a scratch database to run the contract against Postgres")
	}
	pg, err := store.NewPostgres(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pg.Close)
	runContract(t, func(t *testing.T) store.Store { return pg })
}

// suffix keeps rows unique per run so the Postgres half can share a database
// with older runs without cleaning up after itself.
func suffix() string {
	return strings.ToLower(id.New()[:8])
}

func runContract(t *testing.T, newStore func(t *testing.T) store.Store) {
	t.Run("users", func(t *testing.T) { contractUsers(t, newStore(t)) })
	t.Run("registrations", func(t *testing.T) { contractRegistrations(t, newStore(t)) })
	t.Run("families", func(t *testing.T) { contractFamilies(t, newStore(t)) })
	t.Run("matches", func(t *testing.T) { contractMatches(t, newStore(t)) })
}

func contractUsers(t *testing.T, st store.Store) {
	ctx := context.Background()
	s := suffix()
	u := domain.User{
		ID: id.New(), Email: "u-" + s + "@example.com", Username: "player_" + s,
		PasswordHash: "x", Role: domain.RoleParticipant, CreatedAt: time.Now().UTC(),
	}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got, err := st.GetUserByEmail(ctx, u.Email); err != nil || got.ID != u.ID {
		t.Fatalf("by email: %v %q", err, got.ID)
	}
	// D85 — the username lookup is case-insensitive; the email lookup is exact.
	if got, err := st.GetUserByUsername(ctx, strings.ToUpper(u.Username)); err != nil || got.ID != u.ID {
		t.Fatalf("by username (upper): %v %q", err, got.ID)
	}
	if err := st.CreateUser(ctx, u); !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("duplicate email: got %v, want ErrEmailTaken", err)
	}
	other := u
	other.ID = id.New()
	other.Email = "v-" + s + "@example.com"
	if err := st.CreateUser(ctx, other); !errors.Is(err, domain.ErrUsernameTaken) {
		t.Fatalf("duplicate username in another case: got %v, want ErrUsernameTaken", err)
	}

	// R1.3 — the bootstrap promotion is decided by whoever inserts first. The
	// assertion is relative, so it holds on a scratch database that already has
	// an admin: the result must match what CountAdmins said just before.
	before, err := st.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("count admins: %v", err)
	}
	boot := domain.User{
		ID: id.New(), Email: "boot-" + s + "@example.com", Username: "boot_" + s,
		PasswordHash: "x", Role: domain.RoleParticipant, CreatedAt: time.Now().UTC(),
	}
	got, err := st.CreateUserBootstrapping(ctx, boot, true)
	if err != nil {
		t.Fatalf("bootstrap insert: %v", err)
	}
	want := domain.RoleParticipant
	if before == 0 {
		want = domain.RoleAdmin
	}
	if got.Role != want {
		t.Fatalf("bootstrap insert role = %q, want %q (admins before: %d)", got.Role, want, before)
	}
}

func contractRegistrations(t *testing.T, st store.Store) {
	ctx := context.Background()
	s := suffix()
	season, err := st.CreateSeason(ctx, domain.Season{Name: "S " + s, StartsAt: time.Now().UTC(), EndsAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatalf("season: %v", err)
	}
	ev, err := st.CreateEvent(ctx, domain.Event{
		SeasonID: season.ID, Name: "E " + s, Date: time.Now().UTC(),
		Status: domain.EventStatusOpen, JoinCode: strings.ToUpper(s[:6]), DeckSize: 3,
	})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	user := domain.User{
		ID: id.New(), Email: "r-" + s + "@example.com", Username: "reg_" + s,
		PasswordHash: "x", Role: domain.RoleParticipant, CreatedAt: time.Now().UTC(),
	}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatalf("user: %v", err)
	}

	reg, err := st.CreateRegistration(ctx, domain.Registration{
		EventID: ev.ID, UserID: user.ID, Status: domain.RegStatusRegistered,
		ProofCode: strings.ToUpper(s[:6]), CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("registration: %v", err)
	}
	if _, err := st.CreateRegistration(ctx, domain.Registration{
		EventID: ev.ID, UserID: user.ID, Status: domain.RegStatusRegistered,
		ProofCode: "ZZ" + s[:6],
	}); !errors.Is(err, domain.ErrAlreadyRegistered) {
		t.Fatalf("duplicate registration: got %v, want ErrAlreadyRegistered", err)
	}

	// R5.12 — the desk's write only lands while the row is still in a state it
	// validated. This is the primitive the double-press fix rests on.
	reg.Status = domain.RegStatusSubmitted
	if err := st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{domain.RegStatusRegistered}); err != nil {
		t.Fatalf("conditional write in state: %v", err)
	}
	reg.Status = domain.RegStatusConfirmed
	if err := st.UpdateRegistrationIfStatus(ctx, reg, []domain.RegistrationStatus{domain.RegStatusRegistered}); !errors.Is(err, domain.ErrRegistrationChanged) {
		t.Fatalf("conditional write out of state: got %v, want ErrRegistrationChanged", err)
	}
	if got, err := st.GetRegistrationByID(ctx, reg.ID); err != nil || got.Status != domain.RegStatusSubmitted {
		t.Fatalf("a refused write must not touch the row: %v %q", err, got.Status)
	}
	// The unconditional write still works (participant-side edits).
	reg.Status = domain.RegStatusConfirmed
	if err := st.UpdateRegistration(ctx, reg); err != nil {
		t.Fatalf("unconditional write: %v", err)
	}
}

func contractFamilies(t *testing.T, st store.Store) {
	ctx := context.Background()
	s := suffix()
	leader := domain.User{
		ID: id.New(), Email: "l-" + s + "@example.com", Username: "lead_" + s,
		PasswordHash: "x", Role: domain.RoleParticipant, CreatedAt: time.Now().UTC(),
	}
	member := leader
	member.ID = id.New()
	member.Email = "m-" + s + "@example.com"
	member.Username = "memb_" + s
	for _, u := range []domain.User{leader, member} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatalf("user: %v", err)
		}
	}

	now := time.Now().UTC()
	fam, err := st.CreateFamily(ctx, domain.Family{
		ID: id.New(), ManagerUserID: leader.ID, Status: domain.FamilyStatusDraft, CreatedAt: now,
	}, domain.FamilyMember{UserID: leader.ID, JoinedAt: now})
	if err != nil {
		t.Fatalf("create family: %v", err)
	}
	if got, err := st.GetFamilyByManager(ctx, leader.ID); err != nil || got.ID != fam.ID {
		t.Fatalf("by manager: %v", err)
	}

	// Accepting an invite is the only way a second member joins, so the invite
	// row and the membership insert are exercised together.
	inv, err := st.CreateFamilyInvite(ctx, domain.FamilyInvite{
		ID: id.New(), FamilyID: fam.ID, TokenHash: "hash-" + s,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("invite: %v", err)
	}
	if _, _, err := st.AcceptFamilyInvite(ctx, inv.ID, member.ID, now); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := st.GetFamilyMember(ctx, fam.ID, member.ID); err != nil {
		t.Fatalf("member not stored: %v", err)
	}
	// A second accept is refused by the invite's own used_at, not by a race.
	if _, _, err := st.AcceptFamilyInvite(ctx, inv.ID, member.ID, now); err == nil {
		t.Fatal("a used invite must not be accepted twice")
	}

	// Disband frees every member: the membership rows go with the family.
	if err := st.DisbandFamily(ctx, fam.ID); err != nil {
		t.Fatalf("disband: %v", err)
	}
	if _, err := st.GetFamilyByUser(ctx, leader.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("leader after disband: got %v, want ErrNotFound", err)
	}
	if _, err := st.GetFamilyByUser(ctx, member.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("member after disband: got %v, want ErrNotFound", err)
	}
}

func contractMatches(t *testing.T, st store.Store) {
	ctx := context.Background()
	s := suffix()
	season, err := st.CreateSeason(ctx, domain.Season{Name: "M " + s, StartsAt: time.Now().UTC(), EndsAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatalf("season: %v", err)
	}
	mk := func() domain.MatchResult {
		return domain.MatchResult{
			ID: id.New(), SeasonID: season.ID, Source: "challonge-test",
			ExternalID: "ext-" + s, ScoreA: 3,
			A: domain.MatchSide{Name: "A"}, B: domain.MatchSide{Name: "B"},
			CreatedAt: time.Now().UTC(),
		}
	}
	// A single record is written once; the same external id is refused.
	if err := st.RecordMatch(ctx, mk()); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := st.RecordMatch(ctx, mk()); !errors.Is(err, domain.ErrMatchExists) {
		t.Fatalf("duplicate record: got %v, want ErrMatchExists", err)
	}

	// The batch sync upserts instead: a re-sync refreshes the row and reports
	// zero new matches, which is what makes the button idempotent (R10.2).
	m := mk()
	m.ExternalID = "ext2-" + s
	if applied, err := st.RecordMatches(ctx, []domain.MatchResult{m}); err != nil || applied != 1 {
		t.Fatalf("batch insert: %d %v, want 1 new", applied, err)
	}
	m.ScoreA = 2
	if applied, err := st.RecordMatches(ctx, []domain.MatchResult{m}); err != nil || applied != 0 {
		t.Fatalf("batch re-sync: %d %v, want 0 new", applied, err)
	}
	matches, err := st.ListMatchesBySeason(ctx, season.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("season matches = %d, want 2", len(matches))
	}
	for _, got := range matches {
		if got.ExternalID == m.ExternalID && got.ScoreA != 2 {
			t.Fatalf("re-sync did not refresh the row: score %v", got.ScoreA)
		}
	}
}
