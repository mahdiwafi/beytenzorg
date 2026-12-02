package api

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/ratelimit"
)

// R1.10 — a failed sign-in names its kind in a stable `code` beside the message,
// so the form can answer in the reader's language instead of printing the
// server's English prose. The code must not tell an unknown email from a wrong
// password: the sign-in form is not an account-existence oracle.
func TestAC_R1_10_LoginNamesTheKindOfFailure(t *testing.T) {
	h, _ := newApp(t)

	// A wrong password and an email nobody owns answer with the same body,
	// status and code.
	registerToken(t, h, "player@example.com", "blader_one")
	recWrong, bodyWrong := doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"player@example.com","password":"not-the-password"}`, "")
	recUnknown, _ := doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"nobody@example.com","password":"whatever"}`, "")

	if recWrong.Code != http.StatusUnauthorized || recUnknown.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d, unknown email = %d, want 401 for both",
			recWrong.Code, recUnknown.Code)
	}
	if bodyWrong["code"] != "wrong_credentials" {
		t.Fatalf("wrong password: code = %v, want wrong_credentials", bodyWrong["code"])
	}
	if got, want := recUnknown.Body.String(), recWrong.Body.String(); got != want {
		t.Fatalf("an unknown email must be indistinguishable from a wrong password:\n unknown = %s\n wrong   = %s", got, want)
	}
}

// R1.10 — the account is switched off: the credentials were fine, so this is
// 403 and its own code, and the form can say an admin must re-enable it.
func TestAC_R1_10_DisabledAccountHasItsOwnCode(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	rec, body := doJSON(t, h, http.MethodPost, "/api/auth/register",
		`{"email":"player@example.com","password":"password123","username":"blader_one"}`, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: got %d; body=%v", rec.Code, body)
	}
	user, _ := body["user"].(map[string]any)
	id, _ := user["id"].(string)

	if rec, b := doJSON(t, h, http.MethodPatch, "/api/admin/users/"+id, `{"disabled":true}`, admin); rec.Code != http.StatusOK {
		t.Fatalf("disable: got %d; body=%v", rec.Code, b)
	}

	rec, body = doJSON(t, h, http.MethodPost, "/api/auth/login",
		`{"email":"player@example.com","password":"password123"}`, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disabled login: got %d, want 403; body=%v", rec.Code, body)
	}
	if body["code"] != "account_disabled" {
		t.Fatalf("disabled login: code = %v, want account_disabled", body["code"])
	}
}

// R1.10 — the Google door is shelved (D110): production wires the no-op
// verifier, so the route answers with its own code rather than claiming the
// caller's credentials were wrong. No UI mentions it yet.
func TestAC_R1_10_ShelvedGoogleDoorHasItsOwnCode(t *testing.T) {
	h := newTestServer(t)
	rec, body := doJSON(t, h, http.MethodPost, "/api/auth/google", `{"code":"anything"}`, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("google: got %d, want 401; body=%v", rec.Code, body)
	}
	if body["code"] != "google_unavailable" {
		t.Fatalf("google: code = %v, want google_unavailable", body["code"])
	}
}

// R1.10 — too many attempts is its own code, next to the Retry-After the form
// quotes back to the reader.
func TestAC_R1_10_ThrottledLoginHasItsOwnCode(t *testing.T) {
	srv := newServerInstance(t)
	srv.limiter = ratelimit.New(1, time.Minute)
	h := srv.Handler()

	bad := `{"email":"nobody@example.com","password":"whatever"}`
	if _, body := doJSON(t, h, http.MethodPost, "/api/auth/login", bad, ""); body["code"] != "wrong_credentials" {
		t.Fatalf("the allowed attempt: code = %v, want wrong_credentials", body["code"])
	}
	rec, body := doJSON(t, h, http.MethodPost, "/api/auth/login", bad, "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("throttled: got %d, want 429", rec.Code)
	}
	if body["code"] != "too_many_attempts" {
		t.Fatalf("throttled: code = %v, want too_many_attempts", body["code"])
	}
	secs, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want whole seconds >= 1", rec.Header().Get("Retry-After"))
	}
}
