package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

func testService(t *testing.T, st store.Store, google googleVerifier) *AccountService {
	t.Helper()
	issuer := newHMACTokenIssuer([]byte("test-secret-32-bytes-minimum!!"), 24*time.Hour)
	return NewAccountService(st, issuer, google, Config{BootstrapAdmin: true})
}

// AC-R1.5: fresh deployment with zero admins -> first registered user is admin.
func TestAC_R1_5_FirstRegisteredUserBecomesAdmin(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	_, _, err := svc.Register(context.Background(), RegisterInput{
		Email: "first@example.com", Password: "password123", Username: "firstplayer",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	u, err := st.GetUserByEmail(context.Background(), "first@example.com")
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if u.Role != RoleAdmin {
		t.Fatalf("expected first user to be admin, got %q", u.Role)
	}
}

// AC-R1.1: registering with email+password+username returns an account and a valid session.
func TestAC_R1_1_RegisterReturnsAccountAndValidSession(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	// Seed an admin first so the new user is a regular participant.
	svc.Register(context.Background(), RegisterInput{Email: "admin@example.com", Password: "password123", Username: "theadmin"})

	user, token, err := svc.Register(context.Background(), RegisterInput{
		Email: "Player@Example.com", Password: "hunter2secret", Username: "blader_one",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if user.Role != RoleParticipant {
		t.Fatalf("expected participant role, got %q", user.Role)
	}
	if user.Username != "blader_one" {
		t.Fatalf("expected username blader_one, got %q", user.Username)
	}
	// Email should be normalized to lowercase.
	if user.Email != "player@example.com" {
		t.Fatalf("expected normalized email, got %q", user.Email)
	}
	// Password must be stored hashed, never plaintext.
	if user.PasswordHash == "" || strings.Contains(user.PasswordHash, "hunter2secret") {
		t.Fatalf("password must be stored as a hash, got %q", user.PasswordHash)
	}
	// The issued session must be valid (verifies signature + subject).
	claims, err := svc.tokens.Verify(token)
	if err != nil {
		t.Fatalf("issued token must verify: %v", err)
	}
	if claims.Subject != user.ID {
		t.Fatalf("token subject = %q, want %q", claims.Subject, user.ID)
	}
}

// AC-R1.4: duplicate username is rejected (409 at HTTP layer).
func TestAC_R1_4_DuplicateUsernameRejected(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	svc.Register(context.Background(), RegisterInput{Email: "a@example.com", Password: "password123", Username: "same_name"})

	_, _, err := svc.Register(context.Background(), RegisterInput{
		Email: "b@example.com", Password: "password123", Username: "same_name",
	})
	if err == nil {
		t.Fatal("expected error for duplicate username, got nil")
	}
	if !isUsernameTaken(err) {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}
}

// AC-R1.4b: duplicate email is also rejected.
func TestAC_R1_4b_DuplicateEmailRejected(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{})
	svc.Register(context.Background(), RegisterInput{Email: "dup@example.com", Password: "password123", Username: "one"})
	_, _, err := svc.Register(context.Background(), RegisterInput{Email: "dup@example.com", Password: "password123", Username: "two"})
	if err == nil || !isEmailTaken(err) {
		t.Fatalf("expected ErrEmailTaken, got %v", err)
	}
}

// AC-R1.2: Google login creates an account (or links) and returns a valid session.
func TestAC_R1_2_GoogleLoginCreatesAndLinksAccount(t *testing.T) {
	st := store.NewMemoryStore()
	svc := testService(t, st, fakeGoogle{googleSub: "google-abc", email: "gmail.user@gmail.com"})

	user, token, err := svc.LoginWithGoogle(context.Background(), "some-auth-code")
	if err != nil {
		t.Fatalf("google login: %v", err)
	}
	if user.GoogleSub == nil || *user.GoogleSub != "google-abc" {
		t.Fatalf("expected google_sub to be stored")
	}
	if _, err := svc.tokens.Verify(token); err != nil {
		t.Fatalf("issued token must verify: %v", err)
	}

	// Second login with same Google account links to the existing account (no dup).
	user2, _, err := svc.LoginWithGoogle(context.Background(), "some-auth-code")
	if err != nil {
		t.Fatalf("second google login: %v", err)
	}
	if user2.ID != user.ID {
		t.Fatalf("google login should reuse the same account, got %q then %q", user.ID, user2.ID)
	}
}

// D85 — spaces, dots, dashes and apostrophes are allowed inside a username,
// and whitespace is collapsed before it is stored.
func TestD85_UsernameAllowsSpacesAndPunctuation(t *testing.T) {
	cases := []struct{ input, want string }{
		{"Wafi Bey", "Wafi Bey"},
		{"  wafi   bey  ", "wafi bey"},
		{"wafi-bey", "wafi-bey"},
		{"wafi.bey", "wafi.bey"},
		{"wafi'bey", "wafi'bey"},
		{"_wafi_", "_wafi_"},
	}
	for i, tc := range cases {
		svc := testService(t, store.NewMemoryStore(), fakeGoogle{})
		u, _, err := svc.Register(context.Background(), RegisterInput{
			Email: "player@example.com", Password: "password123", Username: tc.input,
		})
		if err != nil {
			t.Fatalf("case %d (%q): %v", i, tc.input, err)
		}
		if u.Username != tc.want {
			t.Fatalf("case %d: stored %q, want %q", i, u.Username, tc.want)
		}
	}
}

// D85 — punctuation cannot lead or trail a username, and the old 3–20 limit
// still applies.
func TestD85_UsernameStillRejectsBadEdgesAndLengths(t *testing.T) {
	for _, username := range []string{"-wafi", "wafi-", ".wafi", "wafi.", "wafi!", "ab", "abcdefghijklmnopqrstu"} {
		svc := testService(t, store.NewMemoryStore(), fakeGoogle{})
		_, _, err := svc.Register(context.Background(), RegisterInput{
			Email: "player@example.com", Password: "password123", Username: username,
		})
		if !errors.Is(err, domain.ErrInvalidUsername) {
			t.Fatalf("%q: err = %v, want ErrInvalidUsername", username, err)
		}
	}
}

// D85 — "wafi" and "Wafi" are the same name.
func TestD85_UsernameUniquenessIgnoresCase(t *testing.T) {
	svc := testService(t, store.NewMemoryStore(), fakeGoogle{})
	if _, _, err := svc.Register(context.Background(), RegisterInput{
		Email: "first@example.com", Password: "password123", Username: "wafi",
	}); err != nil {
		t.Fatalf("first register: %v", err)
	}
	_, _, err := svc.Register(context.Background(), RegisterInput{
		Email: "second@example.com", Password: "password123", Username: "Wafi",
	})
	if !errors.Is(err, domain.ErrUsernameTaken) {
		t.Fatalf("second register: err = %v, want ErrUsernameTaken", err)
	}
}

// AC-R1.3 is HTTP-level (401 on missing/invalid token) and covered in the API layer tests.
var _ = context.Background

// D84 — a rejected registration names the field that broke the rule, rather
// than folding every check into the same "invalid input".
func TestRegisterNamesTheInvalidField(t *testing.T) {
	svc := testService(t, store.NewMemoryStore(), fakeGoogle{})
	cases := []struct {
		name string
		in   RegisterInput
		want error
	}{
		{"email", RegisterInput{Email: "not-an-email", Password: "password123", Username: "player_one"}, domain.ErrInvalidEmail},
		{"password", RegisterInput{Email: "a@example.com", Password: "short", Username: "player_one"}, domain.ErrWeakPassword},
		{"username", RegisterInput{Email: "b@example.com", Password: "password123", Username: "player!"}, domain.ErrInvalidUsername},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := svc.Register(context.Background(), tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
