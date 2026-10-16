package api

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/ratelimit"
)

// AC-R1.8 — per-IP rate limits. One IP gets its handful of attempts, then 429
// with a Retry-After; another IP (and another action from the same IP) is
// untouched, because a limit is per door per caller, not a global switch.
func TestAC_R1_8_RateLimitPerIP(t *testing.T) {
	srv := newServerInstance(t)
	srv.limiter = ratelimit.New(3, time.Minute)
	h := srv.Handler()

	login := func(body string, ip string) (*http.Response, int, string) {
		rec, _ := doJSONFrom(t, h, http.MethodPost, "/api/auth/login", body, "", ip)
		retry := rec.Header().Get("Retry-After")
		return rec.Result(), rec.Code, retry
	}
	bad := `{"email":"nobody@example.com","password":"whatever"}`

	for i := 1; i <= 3; i++ {
		if _, code, _ := login(bad, "1.2.3.4"); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i, code)
		}
	}
	_, code, retry := login(bad, "1.2.3.4")
	if code != http.StatusTooManyRequests {
		t.Fatalf("the attempt past the burst: got %d, want 429", code)
	}
	secs, err := strconv.Atoi(retry)
	if err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want whole seconds >= 1", retry)
	}

	// Another IP is unaffected — the limit is per caller, not global.
	if _, code, _ := login(bad, "5.6.7.8"); code != http.StatusUnauthorized {
		t.Fatalf("a second IP: got %d, want 401 (unaffected)", code)
	}

	// Registering from the limited IP still works: the buckets are per action,
	// so burning login attempts does not stop someone creating an account.
	rec, body := doJSONFrom(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"fresh@example.com","password":"password123","username":"fresh_one"}`, "", "1.2.3.4")
	if rec.Code != http.StatusCreated {
		t.Fatalf("register from the limited IP: got %d; body=%v", rec.Code, body)
	}
}

// AC-R1.8 — the disable switch. A disabled account cannot sign in or register,
// keeps the token it already holds until it expires (D60's honest limit), and
// loses nothing: its registrations still resolve in the admin views. The last
// admin cannot be disabled (409).
func TestAC_R1_8_DisableAccount(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	seasonID := createSeason(t, h, admin)

	openID := createEventFor(t, h, admin, seasonID)
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/events/"+openID, `{"status":"open"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("open event: got %d", rec.Code)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+openID+"/register", "", player); rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d; body=%v", rec.Code, body)
	}

	// Find the player's id in the admin list.
	_, listBody := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	playerID := userIDByName(t, listBody, "blader_one")

	rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"disabled":true}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable: got %d; body=%v", rec.Code, body)
	}
	u, _ := body["user"].(map[string]any)
	if u["disabled"] != true {
		t.Fatalf("disabled = %v, want true", u["disabled"])
	}
	if msg, _ := body["message"].(string); msg == "" {
		t.Fatal("the disable response should say what happened")
	}

	// Sign-in is refused with 403 — the credentials were fine, the account is off.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"player@example.com","password":"password123"}`, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("login on a disabled account: got %d, want 403", rec.Code)
	}

	// The token issued before the disable still works — the limit D60 states
	// plainly rather than pretending a revoke list exists.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/auth/me", "", player); rec.Code != http.StatusOK {
		t.Fatalf("me with an old token: got %d, want 200 (the honest limit)", rec.Code)
	}
	// But registering for an event through that token is refused: the switch has
	// to mean something to the one caller already signed in.
	secondID := createEventFor(t, h, admin, seasonID)
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/events/"+secondID, `{"status":"open"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("open second event: got %d", rec.Code)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+secondID+"/register", "", player); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled register: got %d, want 403; body=%v", rec.Code, body)
	}

	// Nothing was deleted: the registration is still in the admin queue.
	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/events/"+openID+"/registrations", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("queue: got %d", rec.Code)
	}
	regs, _ := body["registrations"].([]any)
	if len(regs) != 1 {
		t.Fatalf("queue = %v, want the disabled player's registration intact", body["registrations"])
	}

	// The last admin cannot be disabled — same guard as demotion (R1.6).
	adminID := userIDByName(t, listBody, "theadmin")
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+adminID, `{"disabled":true}`, admin); rec.Code != http.StatusConflict {
		t.Fatalf("disable the last admin: got %d; body=%v, want 409", rec.Code, body)
	}

	// Reversible: an admin turns it back on and the player signs in again.
	if rec, body := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{"disabled":false}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("re-enable: got %d; body=%v", rec.Code, body)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"player@example.com","password":"password123"}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("login after re-enabling: got %d, want 200", rec.Code)
	}

	// A body with nothing to change is a plain 400, not a silent no-op.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+playerID, `{}`, admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty patch: got %d, want 400", rec.Code)
	}
}

// AC-R1.8 — the activity column and the never-played filter: the admin list
// carries each account's rated games and registrations, and the filter keeps
// only the accounts with neither.
func TestAC_R1_8_NeverPlayedFilter(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	player := registerToken(t, h, "player@example.com", "blader_one")
	registerToken(t, h, "spam@example.com", "dummy_account")
	seasonID := createSeason(t, h, admin)

	openID := createEventFor(t, h, admin, seasonID)
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/events/"+openID, `{"status":"open"}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("open event: got %d", rec.Code)
	}
	if rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+openID+"/register", "", player); rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d; body=%v", rec.Code, body)
	}

	rec, body := doJSON(t, h, http.MethodGet, "/api/admin/users", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %d", rec.Code)
	}
	users, _ := body["users"].([]any)
	if len(users) != 3 {
		t.Fatalf("users = %d, want 3", len(users))
	}
	// Every row carries the two counts and the switch (R1.8).
	for _, raw := range users {
		u, _ := raw.(map[string]any)
		if _, ok := u["games"]; !ok {
			t.Fatalf("row is missing games: %v", u)
		}
		if _, ok := u["registrations"]; !ok {
			t.Fatalf("row is missing registrations: %v", u)
		}
		if u["disabled"] != false {
			t.Fatalf("disabled = %v, want false", u["disabled"])
		}
	}
	if got := countField(body, "blader_one", "registrations"); got != 1 {
		t.Fatalf("blader_one registrations = %d, want 1", got)
	}
	if got := countField(body, "blader_one", "games"); got != 0 {
		t.Fatalf("blader_one games = %d, want 0", got)
	}

	// The filter keeps only accounts with nothing at all: the dummy account and
	// the admin, who has played nothing either — never the registered player.
	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/users?filter=never_played", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered list: got %d", rec.Code)
	}
	users, _ = body["users"].([]any)
	names := map[string]bool{}
	for _, raw := range users {
		u, _ := raw.(map[string]any)
		name, _ := u["username"].(string)
		names[name] = true
	}
	if !names["dummy_account"] {
		t.Fatalf("the never-played filter dropped the dummy account: %v", names)
	}
	if names["blader_one"] {
		t.Fatalf("the never-played filter kept a registered player: %v", names)
	}
	if len(users) != 2 {
		t.Fatalf("filtered users = %d, want 2 (dummy + admin)", len(users))
	}

	// An unknown filter is refused rather than silently ignored.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/admin/users?filter=maybe", "", admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown filter: got %d, want 400", rec.Code)
	}
}

// userIDByName reads one account's id out of a user-list body.
func userIDByName(t *testing.T, body map[string]any, name string) string {
	t.Helper()
	users, _ := body["users"].([]any)
	for _, raw := range users {
		u, _ := raw.(map[string]any)
		if u["username"] == name {
			id, _ := u["id"].(string)
			return id
		}
	}
	t.Fatalf("no account named %s in %v", name, body["users"])
	return ""
}

// countField reads one numeric activity field for one named account.
func countField(body map[string]any, name, field string) int {
	users, _ := body["users"].([]any)
	for _, raw := range users {
		u, _ := raw.(map[string]any)
		if u["username"] == name {
			n, _ := u[field].(float64)
			return int(n)
		}
	}
	return -1
}
