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
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Wire-format tests lock the Challonge v2.1 (JSON:API) request/response
// shapes: v1-api-key header auth (Authorization-Type: v1), Content-Type
// application/vnd.api+json, Accept application/json, and the data/attributes
// envelopes. Locked so adjustments happen in one place.

// newTestAPI builds an httpAPI pointed at a test server, addressed inside the
// club's community (D56) — every path is /communities/<permalink>/tournaments/…
func newTestAPI(ts *httptest.Server) *httpAPI {
	return &httpAPI{base: ts.URL, key: "k123", community: "Beytenzorg", hc: ts.Client()}
}

// ResolveTournament: GET /communities/<c>/tournaments/<slug>, decodes id + link.
func TestHTTPAPI_ResolveTournament(t *testing.T) {
	var gotHeaders map[string]string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/communities/Beytenzorg/tournaments/sardxdw8" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotHeaders = map[string]string{
			"auth-type":     r.Header.Get("Authorization-Type"),
			"authorization": r.Header.Get("Authorization"),
			"content-type":  r.Header.Get("Content-Type"),
			"accept":        r.Header.Get("Accept"),
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"77","type":"tournament","attributes":{"url":"sardxdw8","full_challonge_url":"https://challonge.com/sardxdw8","group_stage_enabled":true,"group_stage_options":{"stage_type":"swiss","swiss_rounds":6,"rr_iterations":1}}}}`))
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
	if tour.GroupStage == nil || tour.GroupStage.StageType != "swiss" ||
		tour.GroupStage.SwissRounds != 6 || tour.GroupStage.RRIterations != 1 {
		t.Fatalf("group stage = %+v", tour.GroupStage)
	}
	if gotHeaders["auth-type"] != "v1" || gotHeaders["authorization"] != "k123" ||
		gotHeaders["content-type"] != "application/vnd.api+json" || gotHeaders["accept"] != "application/json" {
		t.Fatalf("headers = %v", gotHeaders)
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
		AddParticipantInput{Name: "blader_one"})
	if err != nil {
		t.Fatalf("add participant: %v", err)
	}
	if pid != 303765640 {
		t.Fatalf("participant id = %d, want 303765640", pid)
	}
	if gotPath != "/communities/Beytenzorg/tournaments/18457341/participants" {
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

// Challonge's JSON:API error envelope {"errors":[{detail,…}]} becomes a clear
// ErrChallonge carrying the flattened details.
func TestHTTPAPI_ErrorEnvelope(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"Tournament not found","source":{"pointer":"/data/attributes/url"},"status":422},{"detail":{"ranking":["must be filled"]},"source":{"pointer":"/data/attributes/round_robin_options"},"status":422}]}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	_, err := c.ResolveTournament(context.Background(), "nope")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want domain.ErrChallonge", err)
	}
	if !strings.Contains(err.Error(), "Tournament not found") || !strings.Contains(err.Error(), "must be filled") {
		t.Fatalf("error does not carry Challonge detail: %v", err)
	}
}

// A 422 from the participant add saying the name is taken is classified so the
// service can adopt the existing participant (D104). Any other 422 stays a
// plain Challonge failure.
func TestHTTPAPI_DuplicateParticipantIsClassified(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"has already been taken","status":422}]}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	_, err := c.AddParticipant(context.Background(), "77", AddParticipantInput{Name: "kalman"})
	if !errors.Is(err, ErrParticipantExists) {
		t.Fatalf("error = %v, want ErrParticipantExists", err)
	}
	if !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("error = %v, want it to still wrap ErrChallonge", err)
	}
	if !strings.Contains(err.Error(), "has already been taken") {
		t.Fatalf("error lost the Challonge detail: %v", err)
	}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"Tournament not found"}]}`))
	}))
	defer other.Close()
	if _, err := newTestAPI(other).AddParticipant(context.Background(), "77", AddParticipantInput{Name: "kalman"}); errors.Is(err, ErrParticipantExists) {
		t.Fatalf("an unrelated 422 must not be classified as a duplicate: %v", err)
	}
}

// A transient 429/5xx on a read is retried, so a momentarily overloaded
// Challonge does not turn an admin's sync into a failed request (R10). The
// second attempt is the one that succeeds.
func TestHTTPAPI_RetriesTransientRead(t *testing.T) {
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"errors":[{"detail":"temporarily unavailable"}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"77","type":"tournament","attributes":{"url":"sardxdw8","full_challonge_url":"https://challonge.com/sardxdw8"}}}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	tour, err := c.ResolveTournament(context.Background(), "sardxdw8")
	if err != nil {
		t.Fatalf("resolve after a transient 503: %v", err)
	}
	if calls != 2 || tour.ID != "77" {
		t.Fatalf("calls = %d, tournament = %+v, want one retry then the real answer", calls, tour)
	}
}

// A write is never retried: if the first add timed out server-side, repeating
// it could create a second participant.
func TestHTTPAPI_DoesNotRetryWrites(t *testing.T) {
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"temporarily unavailable"}]}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	if _, err := c.AddParticipant(context.Background(), "77", AddParticipantInput{Name: "blader"}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("add error = %v, want ErrChallonge", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want exactly one write attempt", calls)
	}
}

// Without a Challonge api key or community every call fails fast with a clear
// ErrChallonge so an add never silently skips the real bracket.
func TestUnconfiguredAPI_IsClear(t *testing.T) {
	t.Setenv("CHALLONGE_API_KEY", "")
	t.Setenv("CHALLONGE_COMMUNITY", "")
	api := newHTTPAPI()
	if _, err := api.ResolveTournament(context.Background(), "x"); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured resolve error = %v", err)
	}
	if _, err := api.AddParticipant(context.Background(), "1", AddParticipantInput{}); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured add error = %v", err)
	}
	if _, err := api.ListParticipants(context.Background(), "1"); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("unconfigured list error = %v", err)
	}
	// The message names what is missing so the operator can fix it.
	if _, err := api.ResolveTournament(context.Background(), "x"); !strings.Contains(err.Error(), "CHALLONGE_API_KEY") ||
		!strings.Contains(err.Error(), "CHALLONGE_COMMUNITY") {
		t.Fatalf("unconfigured error should name the missing vars: %v", err)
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
	if want := "/communities/Beytenzorg/tournaments/t1/participants?page=1&per_page=250"; gotPath != want {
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
					"winner_id":            float64(p1),
					"suggested_play_order": float64(7),
					"timestamps": map[string]any{
						"updated_at": "2026-10-17T07:20:47.775Z",
					},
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
	if pages[0] != "/communities/Beytenzorg/tournaments/t1/matches?page=1&per_page=250" ||
		pages[1] != "/communities/Beytenzorg/tournaments/t1/matches?page=2&per_page=250" {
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
	if first.PlayOrder != 7 {
		t.Errorf("play order = %d, want 7", first.PlayOrder)
	}
	wantAt := time.Date(2026, 10, 17, 7, 20, 47, 775_000_000, time.UTC)
	if first.PlayedAt == nil || !first.PlayedAt.Equal(wantAt) {
		t.Errorf("played at = %v, want %v (timestamps.updated_at)", first.PlayedAt, wantAt)
	}
	last := ms[len(ms)-1]
	if last.Player1ID == nil || *last.Player1ID != 1002 || last.Player2ID == nil || *last.Player2ID != 1003 {
		t.Fatalf("last (points-derived) match = %+v", last)
	}
}

// UpdateParticipant: PUT /participants/{id} with the JSON:API id + new name.
// It must target the existing participant — a rename is what keeps the RP link
// (the participant id) intact when the "(OTW)" marker comes off.
func TestHTTPAPI_UpdateParticipant(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"303765640","type":"participant","attributes":{"name":"blader_one"}}}`))
	}))
	defer ts.Close()

	c := newTestAPI(ts)
	if err := c.UpdateParticipant(context.Background(), "18457341", 303765640, "blader_one"); err != nil {
		t.Fatalf("update participant: %v", err)
	}
	if gotMethod != http.MethodPut {
		t.Fatalf("method = %s, want PUT", gotMethod)
	}
	if want := "/communities/Beytenzorg/tournaments/18457341/participants/303765640"; gotPath != want {
		t.Fatalf("path = %q, want %q", gotPath, want)
	}
	data, _ := gotBody["data"].(map[string]any)
	if data["type"] != "participants" || data["id"] != "303765640" {
		t.Fatalf("data = %v", data)
	}
	attrs, _ := data["attributes"].(map[string]any)
	if attrs["name"] != "blader_one" {
		t.Fatalf("attributes = %v, want the plain username", attrs)
	}
}
