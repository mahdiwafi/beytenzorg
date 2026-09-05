package bracket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Wire-format tests lock the Challonge v2 request/response shapes so they are
// adjusted in one place when the real API key arrives.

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

	c := &httpAPI{key: "k123", base: ts.URL, hc: ts.Client()}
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

	c := &httpAPI{key: "k", base: ts.URL, hc: ts.Client()}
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

// Challonge's error envelope {"errors":[...]} becomes a clear ErrChallonge.
func TestHTTPAPI_ErrorEnvelope(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":["Url has already been taken","Name can't be blank"]}`))
	}))
	defer ts.Close()

	c := &httpAPI{key: "k", base: ts.URL, hc: ts.Client()}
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

// Without CHALLONGE_API_KEY every call fails fast with a clear ErrChallonge so
// an add never silently skips the real bracket.
func TestUnconfiguredAPI_IsClear(t *testing.T) {
	t.Setenv("CHALLONGE_API_KEY", "")
	api := newHTTPAPI()
	if _, err := api.CreateTournament(context.Background(), CreateTournamentInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured create error = %v", err)
	}
	if _, err := api.AddParticipant(context.Background(), "1", AddParticipantInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured add error = %v", err)
	}
}
