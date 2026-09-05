package bracket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Wire-format tests lock the Challonge v2 request/response shapes (including
// the OAuth client-credentials token exchange) so they are adjusted in one
// place when the real credentials arrive.

func TestHTTPAPI_CreateTournament(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"tournament":{"id":1234,"url":"blaze-cup-s1","full_challonge_url":"https://challonge.com/blaze-cup-s1","state":"pending","tournament_type":"round robin"}}`))
	}))
	defer ts.Close()

	c := &httpAPI{base: ts.URL, hc: ts.Client(), tok: &staticTokenSource{access: "k123"}}
	tour, err := c.CreateTournament(context.Background(), CreateTournamentInput{
		Name: "Blaze Cup · Stage 1 (Round Robin)", TournamentType: "round robin",
		RegistrationType: "closed", URL: "blaze-cup-s1",
	})
	if err != nil {
		t.Fatalf("create tournament: %v", err)
	}
	if tour.ID != "1234" || tour.URL != "https://challonge.com/blaze-cup-s1" {
		t.Fatalf("tournament = %+v", tour)
	}
	if gotPath != "/tournaments.json" {
		t.Fatalf("path = %q, want /tournaments.json", gotPath)
	}
	if gotAuth != "Bearer k123" {
		t.Fatalf("auth = %q", gotAuth)
	}
	tn, _ := gotBody["tournament"].(map[string]any)
	if tn == nil || tn["name"] != "Blaze Cup · Stage 1 (Round Robin)" ||
		tn["tournament_type"] != "round robin" || tn["registration_type"] != "closed" || tn["url"] != "blaze-cup-s1" {
		t.Fatalf("request body = %v", gotBody)
	}
}

func TestHTTPAPI_AddParticipant(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"participant":{"id":9001,"name":"blader_one","email":"b@example.com"}}`))
	}))
	defer ts.Close()

	c := &httpAPI{base: ts.URL, hc: ts.Client(), tok: &staticTokenSource{access: "k"}}
	pid, err := c.AddParticipant(context.Background(), "1234",
		AddParticipantInput{Name: "blader_one", Email: "b@example.com"})
	if err != nil {
		t.Fatalf("add participant: %v", err)
	}
	if pid != 9001 {
		t.Fatalf("participant id = %d, want 9001", pid)
	}
	if gotPath != "/tournaments/1234/participants.json" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer k" {
		t.Fatalf("auth = %q", gotAuth)
	}
	p, _ := gotBody["participant"].(map[string]any)
	if p == nil || p["name"] != "blader_one" || p["email"] != "b@example.com" {
		t.Fatalf("request body = %v", gotBody)
	}
}

// The OAuth client-credentials exchange sends the client id + secret as a form
// body and caches the returned access_token for the API calls.
func TestOAuthToken_ExchangeAnd401Refresh(t *testing.T) {
	var tokenCalls int32
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&tokenCalls, 1)
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.PostForm.Get("grant_type") != "client_credentials" ||
			r.PostForm.Get("client_id") != "cid" || r.PostForm.Get("client_secret") != "csec" {
			t.Errorf("token request form = %v", r.PostForm)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok-1","token_type":"Bearer","expires_in":300}`))
	}))
	defer tokenSrv.Close()

	apiCalls := 0
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls++
		if apiCalls == 1 { // force one refresh to prove the 401 retry
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errors":["unauthorized"]}`))
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok-1" {
			t.Errorf("api auth = %q, want Bearer tok-1", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tournament":{"id":55,"url":"x","full_challonge_url":"https://challonge.com/x"}}`))
	}))
	defer apiSrv.Close()

	c := &httpAPI{base: apiSrv.URL, hc: apiSrv.Client(),
		tok: &oauthTokenSource{
			clientID: "cid", clientSecret: "csec", tokenURL: tokenSrv.URL, hc: tokenSrv.Client(),
		},
	}
	tour, err := c.CreateTournament(context.Background(), CreateTournamentInput{Name: "X", URL: "x"})
	if err != nil {
		t.Fatalf("create after token refresh: %v", err)
	}
	if tour.ID != "55" {
		t.Fatalf("tournament id = %q, want 55", tour.ID)
	}
	if got := atomic.LoadInt32(&tokenCalls); got != 2 {
		t.Fatalf("token fetched %d times, want 2 (initial + after 401)", got)
	}
}

// Challonge's error envelope {"errors":[...]} becomes a clear ErrChallonge.
func TestHTTPAPI_ErrorEnvelope(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":["Url has already been taken","Name can't be blank"]}`))
	}))
	defer ts.Close()

	c := &httpAPI{base: ts.URL, hc: ts.Client(), tok: &staticTokenSource{access: "k"}}
	_, err := c.CreateTournament(context.Background(), CreateTournamentInput{URL: "x"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want domain.ErrChallonge", err)
	}
	if !strings.Contains(err.Error(), "already been taken") {
		t.Fatalf("error does not carry Challonge detail: %v", err)
	}
}

// Without any Challonge v2 credentials every call fails fast with a clear
// ErrChallonge so an add never silently skips the real bracket.
func TestUnconfiguredAPI_IsClear(t *testing.T) {
	t.Setenv("CHALLONGE_CLIENT_ID", "")
	t.Setenv("CHALLONGE_CLIENT_SECRET", "")
	t.Setenv("CHALLONGE_ACCESS_TOKEN", "")
	api := newHTTPAPI()
	if _, err := api.CreateTournament(context.Background(), CreateTournamentInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured create error = %v", err)
	}
	if _, err := api.AddParticipant(context.Background(), "1", AddParticipantInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured add error = %v", err)
	}
}
