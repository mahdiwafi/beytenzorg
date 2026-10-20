package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// seedAdminAndPlayer registers two accounts: the first is the bootstrap admin.
func seedAdminAndPlayer(t *testing.T, svc *AccountService, st *store.MemoryStore) (admin, player domain.User) {
	t.Helper()
	ctx := context.Background()
	for _, in := range []RegisterInput{
		{Email: "admin@example.com", Password: "password123", Username: "theadmin"},
		{Email: "player@example.com", Password: "password123", Username: "blader_one"},
	} {
		if _, _, err := svc.Register(ctx, in); err != nil {
			t.Fatalf("register %s: %v", in.Username, err)
		}
	}
	admin, err := st.GetUserByUsername(ctx, "theadmin")
	if err != nil {
		t.Fatalf("get admin: %v", err)
	}
	player, err = st.GetUserByUsername(ctx, "blader_one")
	if err != nil {
		t.Fatalf("get player: %v", err)
	}
	return admin, player
}

// R1.6 — an existing admin grants the role, and it sticks.
func TestSetRolePromotes(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	admin, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	if _, err := svc.SetRole(ctx, player.ID, RoleAdmin); err != nil {
		t.Fatalf("promote: %v", err)
	}
	n, err := st.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("count admins: %v", err)
	}
	if n != 2 {
		t.Fatalf("admins = %d, want 2", n)
	}
	got, err := st.GetUserByID(ctx, player.ID)
	if err != nil {
		t.Fatalf("get player: %v", err)
	}
	if got.Role != domain.RoleAdmin {
		t.Fatalf("role = %q, want admin (the change must be persisted)", got.Role)
	}

	// Demoting back is allowed while another admin remains.
	if _, err := svc.SetRole(ctx, player.ID, RoleParticipant); err != nil {
		t.Fatalf("demote: %v", err)
	}
	if _, err := svc.SetRole(ctx, admin.ID, RoleParticipant); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("demoting the last admin = %v, want ErrLastAdmin", err)
	}
}

// R1.6 — setting the role a user already has changes nothing and is not an error.
func TestSetRoleIsIdempotent(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	u, err := svc.SetRole(ctx, player.ID, RoleParticipant)
	if err != nil {
		t.Fatalf("set same role: %v", err)
	}
	if u.Role != domain.RoleParticipant {
		t.Fatalf("role = %q, want participant", u.Role)
	}
	// Promoting an already-admin user is likewise a no-op, not an error.
	u, err = svc.SetRole(ctx, u.ID, RoleAdmin)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if _, err := svc.SetRole(ctx, u.ID, RoleAdmin); err != nil {
		t.Fatalf("promote again: %v", err)
	}
}

// R1.6 — only "admin" and "participant" are roles, and the target must exist.
func TestSetRoleValidates(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	if _, err := svc.SetRole(ctx, player.ID, domain.Role("superuser")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("unknown role = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.SetRole(ctx, "nope", RoleAdmin); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown user = %v, want ErrNotFound", err)
	}
	if _, err := svc.SetRole(ctx, player.ID, domain.Role("")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("empty role = %v, want ErrInvalidInput", err)
	}
}

// R1.6 — the admin list is stable, oldest account first, and carries roles.
func TestListUsersOldestFirst(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	admin, player := seedAdminAndPlayer(t, svc, st)

	users, err := svc.ListUsers(context.Background())
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("users = %d, want 2", len(users))
	}
	if users[0].ID != admin.ID || users[1].ID != player.ID {
		t.Fatalf("order = %s,%s; want the bootstrap admin first", users[0].Username, users[1].Username)
	}
	if users[0].Role != domain.RoleAdmin || users[1].Role != domain.RoleParticipant {
		t.Fatalf("roles = %q,%q", users[0].Role, users[1].Role)
	}
}

// D86 — an admin can rename an account; the name is normalized, and the
// case-insensitive uniqueness rule applies to the new spelling.
func TestSetUsername(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	got, err := svc.SetUsername(ctx, player.ID, "  Wafi   Bey  ")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got.Username != "Wafi Bey" {
		t.Fatalf("username = %q, want normalized %q", got.Username, "Wafi Bey")
	}
	stored, err := st.GetUserByUsername(ctx, "wafi bey")
	if err != nil || stored.ID != player.ID {
		t.Fatalf("lookup by folded name: %v (%q)", err, stored.Username)
	}

	// Renaming onto another account's name is refused, regardless of case.
	if _, err := svc.SetUsername(ctx, player.ID, "THEADMIN"); !errors.Is(err, domain.ErrUsernameTaken) {
		t.Fatalf("taken name: err = %v, want ErrUsernameTaken", err)
	}
	// The shape rules are the registration rules.
	if _, err := svc.SetUsername(ctx, player.ID, "-wafi"); !errors.Is(err, domain.ErrInvalidUsername) {
		t.Fatalf("invalid name: err = %v, want ErrInvalidUsername", err)
	}
	// Changing only the case of one's own name is allowed.
	if _, err := svc.SetUsername(ctx, player.ID, "WAFI BEY"); err != nil {
		t.Fatalf("case-only rename of own name: %v", err)
	}
}

// D87 — staff is a real role, and demoting the last admin to the desk is
// refused exactly like demoting them to participant.
func TestD87_StaffRoleAndLastAdmin(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	admin, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	got, err := svc.SetRole(ctx, player.ID, RoleStaff)
	if err != nil {
		t.Fatalf("make staff: %v", err)
	}
	if got.Role != domain.RoleStaff {
		t.Fatalf("role = %q, want staff", got.Role)
	}
	if _, err := svc.SetRole(ctx, admin.ID, RoleStaff); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("last admin to staff = %v, want ErrLastAdmin", err)
	}
}
