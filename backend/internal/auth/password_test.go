package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

// R1.7 — a participant asks for a reset, an admin issues a temp password, and
// that password signs in and replaces the old one.
func TestPasswordResetRequestAndIssue(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	// An unknown address is silent — the endpoint must not reveal who exists.
	if err := svc.RequestPasswordReset(ctx, "ghost@example.com"); err != nil {
		t.Fatalf("unknown email: %v", err)
	}
	// A known address flags the account (case-insensitively).
	if err := svc.RequestPasswordReset(ctx, "Player@Example.com"); err != nil {
		t.Fatalf("request: %v", err)
	}
	flagged, err := st.GetUserByID(ctx, player.ID)
	if err != nil {
		t.Fatalf("get player: %v", err)
	}
	if flagged.PasswordResetRequestedAt == nil {
		t.Fatal("reset request was not recorded")
	}

	u, temp, err := svc.IssuePasswordReset(ctx, player.ID)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if len(temp) < 8 {
		t.Fatalf("temp password too short: %q", temp)
	}
	if u.PasswordResetRequestedAt != nil {
		t.Fatal("issuing a reset must clear the request flag")
	}

	// The temp password signs in; the old one no longer does.
	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", temp); err != nil {
		t.Fatalf("login with temp password: %v", err)
	}
	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", "password123"); !errors.Is(err, domain.ErrWrongPassword) {
		t.Fatalf("old password still works: err = %v", err)
	}
}

// R1.7 — changing your own password needs the current one and a long enough new one.
func TestChangePassword(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	if err := svc.ChangePassword(ctx, player.ID, "wrong", "brandnew123"); !errors.Is(err, domain.ErrWrongPassword) {
		t.Fatalf("wrong current: err = %v, want ErrWrongPassword", err)
	}
	if err := svc.ChangePassword(ctx, player.ID, "password123", "short"); !errors.Is(err, domain.ErrWeakPassword) {
		t.Fatalf("short new password: err = %v, want ErrWeakPassword", err)
	}
	if err := svc.ChangePassword(ctx, player.ID, "password123", "brandnew123"); err != nil {
		t.Fatalf("change: %v", err)
	}
	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", "brandnew123"); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
}

// Security — bcrypt only reads the first 72 bytes of a password and errors past
// that. A too-long password is the caller's bad input (422), never a 500.
func TestPasswordLengthLimit(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	ctx := context.Background()
	long := strings.Repeat("a", maxPasswordBytes+1)

	_, _, err := svc.Register(ctx, RegisterInput{
		Email: "long@example.com", Password: long, Username: "longpass",
	})
	if !errors.Is(err, domain.ErrWeakPassword) {
		t.Fatalf("long password at registration: err = %v, want ErrWeakPassword", err)
	}
}

// D98 — the "wants reset" flag is a request, not a label. A successful sign-in
// with the password they still know clears it, and so does changing it: an
// admin should never be asked to issue a temp password for someone who is
// already back in.
func TestResetRequestClearsOnSignInOrChange(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, player := seedAdminAndPlayer(t, svc, st)
	ctx := context.Background()

	if err := svc.RequestPasswordReset(ctx, "player@example.com"); err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, _, err := svc.LoginWithPassword(ctx, "player@example.com", "password123"); err != nil {
		t.Fatalf("login with the old password: %v", err)
	}
	u, err := st.GetUserByID(ctx, player.ID)
	if err != nil {
		t.Fatalf("get player: %v", err)
	}
	if u.PasswordResetRequestedAt != nil {
		t.Fatal("a successful sign-in must clear the reset request")
	}

	// Asking again while signed in, then choosing a new password, clears it too.
	if err := svc.RequestPasswordReset(ctx, "player@example.com"); err != nil {
		t.Fatalf("second request: %v", err)
	}
	if err := svc.ChangePassword(ctx, player.ID, "password123", "brandnew123"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	u, err = st.GetUserByID(ctx, player.ID)
	if err != nil {
		t.Fatalf("get player after change: %v", err)
	}
	if u.PasswordResetRequestedAt != nil {
		t.Fatal("changing the password must clear the reset request")
	}
}
