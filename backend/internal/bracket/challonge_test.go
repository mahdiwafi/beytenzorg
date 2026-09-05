package bracket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Wire-format tests lock the Challonge v2.1 (JSON:API) request/response
// shapes: v1-api-key header auth (Authorization-Type: v1), Content-Type
// application/vnd.api+json, Accept application/json, and the data/attributes
// envelopes. Locked so adjustments happen in one place.

func newTestAPI(ts *httptest.Server) *httpAPI {
	return &httpAPI{base: ts.URL, key: "k123", hc: ts.Client()}
}

func TestHTTPAPI_CreateTournament(t *testing.T) {
	var gotMethod, gotPath string
	var gotHeaders map[string]string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotHeaders = map[string]string{
			"auth-type":     r.Header.Get("Authorization-Type"),
			"authorization": r.Header.Get("Authorization"),
			"content-type":  r.Header.Get("Content-Type"),
			"accept":        r.Header.Get("Accept"),
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"data":{"id":"18457341","type":"tournament","attributes":{"url":"sardxdw8","full_challonge_url":"https://challonge.com/sardxdw8"}}}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	tour, err := c.CreateTournament(context.Background(), CreateTournamentInput{
		Name: "Blaze Cup · Groups → Double Elim",
	})
	if err != nil {
		t.Fatalf("create tournament: %v", err)
	}
	if tour.ID != "18457341" || tour.URL != "https://challonge.com/sardxdw8" {
		t.Fatalf("tournament = %+v", tour)
	}
	if gotMethod != http.MethodPost || gotPath != "/tournaments" {
		t.Fatalf("request = %s %s, want POST /tournaments", gotMethod, gotPath)
	}
	if gotHeaders["auth-type"] != "v1" || gotHeaders["authorization"] != "k123" ||
		gotHeaders["content-type"] != "application/vnd.api+json" || gotHeaders["accept"] != "application/json" {
		t.Fatalf("headers = %v", gotHeaders)
	}
	data, _ := gotBody["data"].(map[string]any)
	if data["type"] != "tournaments" {
		t.Fatalf("data.type = %v", gotBody)
	}
	attrs, _ := data["attributes"].(map[string]any)
	if attrs["name"] != "Blaze Cup · Groups → Double Elim" {
		t.Fatalf("name = %v", gotBody)
	}
	// Lock the Beytenzorg two-stage format: groups of up to 6 (round robin,
	// single, ranked by points scored) feeding a double-elimination top cut with
	// split participants + placement matches; advance is 4 (power-of-two limit).
	if attrs["tournament_type"] != "double elimination" || attrs["group_stage_enabled"] != true {
		t.Fatalf("tournament_type/group_stage_enabled = %v", gotBody)
	}
	if _, sentURL := attrs["url"]; sentURL {
		t.Fatalf("create must not send url (Challonge auto-generates): %v", gotBody)
	}
	regOpts, _ := attrs["registration_options"].(map[string]any)
	if regOpts["open_signup"] != false {
		t.Fatalf("registration must be closed (open_signup false): %v", gotBody)
	}
	gsOpts, _ := attrs["group_stage_options"].(map[string]any)
	if gsOpts["stage_type"] != "round robin" || gsOpts["group_size"] != float64(6) ||
		gsOpts["participant_count_to_advance_per_group"] != float64(4) ||
		gsOpts["rr_iterations"] != float64(1) || gsOpts["ranked_by"] != "points scored" {
		t.Fatalf("group_stage_options = %v", gotBody)
	}
	deOpts, _ := attrs["double_elimination_options"].(map[string]any)
	if deOpts["split_participants"] != true {
		t.Fatalf("double_elimination_options.split_participants = %v", gotBody)
	}
	mo, _ := attrs["match_options"].(map[string]any)
	if mo["consolation_matches_target_rank"] != float64(3) {
		t.Fatalf("match_options = %v", gotBody)
	}
	if _, hasGF := deOpts["grand_finals_modifier"]; hasGF {
		t.Fatalf("grand_finals_modifier must be left blank (WB must be beaten twice): %v", gotBody)
	}
}

func TestHTTPAPI_AddParticipant(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("Authorization-Type") != "v1" || r.Header.Get("Authorization") != "k123" {
			t.Errorf("auth headers = %v", r.Header)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"303765640","type":"participant","attributes":{"name":"blader_one"}}}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	pid, err := c.AddParticipant(context.Background(), "18457341",
		AddParticipantInput{Name: "blader_one", Email: "player@example.com"})
	if err != nil {
		t.Fatalf("add participant: %v", err)
	}
	if pid != 303765640 {
		t.Fatalf("participant id = %d, want 303765640", pid)
	}
	if gotPath != "/tournaments/18457341/participants" {
		t.Fatalf("path = %q", gotPath)
	}
	data, _ := gotBody["data"].(map[string]any)
	if data["type"] != "participants" {
		t.Fatalf("data.type = %v", gotBody)
	}
	attrs, _ := data["attributes"].(map[string]any)
	if attrs["name"] != "blader_one" {
		t.Fatalf("attributes = %v", gotBody)
	}
	if _, sentEmail := attrs["email"]; sentEmail {
		t.Fatalf("must not send email (v2.1 turns it into a pending invitation): %v", gotBody)
	}
}

func TestHTTPAPI_ResolveTournament(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tournaments/sardxdw8" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"77","type":"tournament","attributes":{"url":"sardxdw8","full_challonge_url":"https://challonge.com/sardxdw8"}}}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	tour, err := c.ResolveTournament(context.Background(), "sardxdw8")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if tour.ID != "77" || tour.URL != "https://challonge.com/sardxdw8" {
		t.Fatalf("tournament = %+v", tour)
	}
}

// Challonge's JSON:API error envelope {"errors":[{detail,…}]} becomes a clear
// ErrChallonge carrying the flattened details.
func TestHTTPAPI_ErrorEnvelope(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"Url has already been taken","source":{"pointer":"/data/attributes/url"},"status":422},{"detail":{"ranking":["must be filled"]},"source":{"pointer":"/data/attributes/round_robin_options"},"status":422}]}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	_, err := c.CreateTournament(context.Background(), CreateTournamentInput{})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want domain.ErrChallonge", err)
	}
	if !strings.Contains(err.Error(), "already been taken") || !strings.Contains(err.Error(), "must be filled") {
		t.Fatalf("error does not carry Challonge detail: %v", err)
	}
}

// Without a Challonge api key every call fails fast with a clear ErrChallonge
// so an add never silently skips the real bracket.
func TestUnconfiguredAPI_IsClear(t *testing.T) {
	t.Setenv("CHALLONGE_API_KEY", "")
	api := newHTTPAPI()
	if _, err := api.CreateTournament(context.Background(), CreateTournamentInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured create error = %v", err)
	}
	if _, err := api.ResolveTournament(context.Background(), "x"); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured resolve error = %v", err)
	}
	if _, err := api.AddParticipant(context.Background(), "1", AddParticipantInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured add error = %v", err)
	}
}

// ListParticipants: GET /participants?page&per_page, decodes name + group id,
// stops on a short page.
func TestHTTPAPI_ListParticipants(t *testing.T) {
	var gotPath string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.String()
		if r.Header.Get("Authorization-Type") != "v1" || r.Header.Get("Authorization") != "k123" {
			t.Errorf("auth headers = %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"100","type":"participant","attributes":{"name":"blader_one","group_id":7}},
			{"id":"101","type":"participant","attributes":{"name":"blader_two","group_id":null}}
		]}`))
	}))
	defer ts.Close()

	parts, err := newTestAPI(ts).ListParticipants(context.Background(), "t1")
	if err != nil {
		t.Fatalf("list participants: %v", err)
	}
	if want := "/tournaments/t1/participants?page=1&per_page=250"; gotPath != want {
		t.Fatalf("path = %q, want %q", gotPath, want)
	}
	if len(parts) != 2 || parts[0].Name != "blader_one" || parts[0].GroupID == nil ||
		*parts[0].GroupID != 7 || parts[1].Name != "blader_two" || parts[1].GroupID != nil {
		t.Fatalf("participants = %+v", parts)
	}
}

// ListMatches pages until a short page and resolves players from the
// player1/player2 relationships (and from points_by_participant when those are
// gone — completed double-elimination matches).
func TestHTTPAPI_ListMatches_PagesUntilShort(t *testing.T) {
	var pages []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages = append(pages, r.URL.String())
		per := 250
		if len(pages) > 1 {
			per = 2 // second page is short -> loop must stop
		}
		items := make([]map[string]any, per)
		for i := 0; i < per; i++ {
			p1 := 1000 + i*2
			p2 := 1001 + i*2
			if len(pages) > 1 {
				// DE-style: no player1/player2 relationships; sides come from
				// points_by_participant.
				items[i] = map[string]any{
					"id":   "9" + fmt.Sprint(i),
					"type": "match",
					"attributes": map[string]any{
						"state": "complete", "scores": "3 - 0", "round": 2, "identifier": "B",
						"winner_id":             float64(p1),
						"points_by_participant": []map[string]any{{"participant_id": float64(p1), "scores": []int{3}}, {"participant_id": float64(p2), "scores": []int{0}}},
					},
				}
				continue
			}
			items[i] = map[string]any{
				"id":   fmt.Sprint(100 + i),
				"type": "match",
				"attributes": map[string]any{
					"state": "complete", "scores": "2 - 1", "round": 1, "identifier": "A",
					"winner_id": float64(p1),
				},
				"relationships": map[string]any{
					"player1": map[string]any{"data": map[string]any{"id": fmt.Sprint(p1), "type": "participant"}},
					"player2": map[string]any{"data": map[string]any{"id": fmt.Sprint(p2), "type": "participant"}},
				},
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
	}))
	defer ts.Close()

	ms, err := newTestAPI(ts).ListMatches(context.Background(), "t1")
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(pages) != 2 {
		t.Fatalf("pages fetched = %d, want 2 (full page then short page)", len(pages))
	}
	if pages[0] != "/tournaments/t1/matches?page=1&per_page=250" ||
		pages[1] != "/tournaments/t1/matches?page=2&per_page=250" {
		t.Fatalf("paths = %v", pages)
	}
	if len(ms) != 252 {
		t.Fatalf("matches = %d, want 250+2 (paging until short page)", len(ms))
	}
	first := ms[0]
	if first.Player1ID == nil || *first.Player1ID != 1000 || first.Player2ID == nil || *first.Player2ID != 1001 ||
		first.WinnerID == nil || *first.WinnerID != 1000 || first.Scores != "2 - 1" || first.Identifier != "A" {
		t.Fatalf("first match = %+v", first)
	}
	last := ms[len(ms)-1]
	if last.Player1ID == nil || *last.Player1ID != 1002 || last.Player2ID == nil || *last.Player2ID != 1003 {
		t.Fatalf("last (points-derived) match = %+v", last)
	}
}
