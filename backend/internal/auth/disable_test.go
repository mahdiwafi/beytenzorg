package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// R1.8 — the disable switch. A disabled account cannot sign in, through either
// door (password or Google), and the switch is reversible; nothing about the
// account is removed.
func TestSetDisabledBlocksSignIn(t *testing.T) {
	st := store.NewMemoryStore()
	// The Google-linked player shares the store with the bootstrap admin.
	svc := testService(t, st, fakeGoogle{googleSub: "g-1", email: "player@example.com"})
	ctx := context.Background()

	if _, _, err := svc.Register(ctx, RegisterInput{
		Email: "admin@example.com", Password: "password123", Username: "theadmin",
	}); err != nil {
		t.Fatalf("register admin: %v", err)
	}
	if _, _, err := svc.LoginWithGoogle(ctx, "code"); err != nil {
		t.Fatalf("google sign-in: %v", err)
	}
	player, err := st.GetUserByEmail(ctx, "player@example.com")
	if err != nil {
		t.Fatalf("get player: %v", err)
	}

	if _, err := svc.SetDisabled(ctx, player.ID, true); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, _, err := svc.LoginWithGoogle(ctx, "code"); !errors.Is(err, domain.ErrAccountDisabled) {
		t.Fatalf("google sign-in on a disabled account: %v, want ErrAccountDisabled", err)
	}

	// Reversible: an admin turns it back on.
	u, err := svc.SetDisabled(ctx, player.ID, false)
	if err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if u.DisabledAt != nil {
		t.Fatal("re-enabled account still carries disabled_at")
	}
	if _, _, err := svc.LoginWithGoogle(ctx, "code"); err != nil {
		t.Fatalf("sign-in after re-enabling: %v", err)
	}

	// Idempotent, and an unknown account is a plain not-found.
	if _, err := svc.SetDisabled(ctx, player.ID, false); err != nil {
		t.Fatalf("enable an already-active account: %v", err)
	}
	if _, err := svc.SetDisabled(ctx, "nope", true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disable an unknown account: %v, want not found", err)
	}
}

// A disabled password account cannot sign in with its password either — the
// check sits after the password so a wrong password still says only that.
func TestSetDisabledBlocksPasswordLogin(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", "password123"); err != nil {
		t.Fatalf("sign-in before disabling: %v", err)
	}
	if _, err := svc.SetDisabled(ctx, player.ID, true); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", "password123"); !errors.Is(err, domain.ErrAccountDisabled) {
		t.Fatalf("password sign-in on a disabled account: %v, want ErrAccountDisabled", err)
	}
	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", "wrong-password"); !errors.Is(err, domain.ErrWrongPassword) {
		t.Fatalf("wrong password on a disabled account: %v, want ErrWrongPassword", err)
	}
}

// The last enabled admin cannot be disabled — the same guard demotion has
// (R1.6), for the same reason: nobody would be left who can administer.
func TestSetDisabledRefusesLastAdmin(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	admin, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	if _, err := svc.SetDisabled(ctx, admin.ID, true); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("disable the only admin: %v, want ErrLastAdmin", err)
	}
	// With a second admin the first may be switched off…
	if _, err := svc.SetRole(ctx, player.ID, RoleAdmin); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if _, err := svc.SetDisabled(ctx, admin.ID, true); err != nil {
		t.Fatalf("disable one of two admins: %v", err)
	}
	// …but the other is now the last *enabled* admin, so it cannot be either.
	if _, err := svc.SetDisabled(ctx, player.ID, true); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("disable the last enabled admin: %v, want ErrLastAdmin", err)
	}
	// Re-enabling an admin is never refused.
	if _, err := svc.SetDisabled(ctx, admin.ID, false); err != nil {
		t.Fatalf("re-enable an admin: %v", err)
	}
}

// R1.8 — the activity the admin list reports: rated games counted for either
// side of a match, and every registration counted once.
func TestUserActivity(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	admin, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	act, err := svc.UserActivity(ctx)
	if err != nil {
		t.Fatalf("activity: %v", err)
	}
	if a := act[player.ID]; a.Games != 0 || a.Registrations != 0 {
		t.Fatalf("fresh account activity = %+v, want zero", a)
	}
	if _, ok := act[admin.ID]; ok {
		t.Fatal("an account with no activity should be absent from the map, not zero-filled")
	}

	if err := st.RecordMatch(ctx, domain.MatchResult{
		ID: "m1", SeasonID: "s1", Source: "test", ExternalID: "e1",
		A:      domain.MatchSide{UserID: player.ID, Name: "blader_one"},
		B:      domain.MatchSide{Name: "guest"}, // a guest has no account (D34)
		ScoreA: 1,
	}); err != nil {
		t.Fatalf("record match: %v", err)
	}
	if err := st.RecordMatch(ctx, domain.MatchResult{
		ID: "m2", SeasonID: "s1", Source: "test", ExternalID: "e2",
		A:      domain.MatchSide{UserID: admin.ID, Name: "theadmin"},
		B:      domain.MatchSide{UserID: player.ID, Name: "blader_one"},
		ScoreA: 0,
	}); err != nil {
		t.Fatalf("record match: %v", err)
	}
	act, err = svc.UserActivity(ctx)
	if err != nil {
		t.Fatalf("activity: %v", err)
	}
	if got := act[player.ID].Games; got != 2 {
		t.Fatalf("player games = %d, want 2 (either side counts)", got)
	}
	if got := act[admin.ID].Games; got != 1 {
		t.Fatalf("admin games = %d, want 1 (the guest side is nobody's)", got)
	}
}
