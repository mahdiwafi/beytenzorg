package bracket

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

const (
	// defaultChallongeBase is the Challonge v2.1 REST API base. v2.1 is JSON:API
	// and is the supported API; v1 is deprecated (at risk of removal). Auth for
	// our own-account, server-to-server use is the documented "old v1 key"
	// alternative (Authorization-Type: v1 + the key) — no OAuth flow needed.
	defaultChallongeBase = "https://api.challonge.com/v2.1"
	httpTimeout          = 20 * time.Second

	// Beytenzorg runs two-stage tournaments (confirmed with the club's real
	// Challonge brackets), so an event's bracket is auto-created as Challonge's
	// two-stage format: a round-robin group stage (groups of up to 6, single
	// round robin, ranked by points scored) feeding a double-elimination top cut
	// with split participants + placement matches. grand_finals_modifier stays
	// blank so the losers-bracket winner must beat the winners-bracket winner
	// twice (1–2 grand finals). Challonge only accepts an advance count that is
	// a power of two — hence 4 per group: a group of ≤4 therefore advances
	// everyone, and two full 6-groups send 8 players to the DE final (the shape
	// real Beytenzorg events use).
	twoStageGroupSize       = 6
	twoStageAdvancePerGroup = 4

	// challongePerPage caps each paged list request. The endpoint never returns
	// more than per_page items, so R6.6 keeps paging until a short page proves
	// the list is exhausted — a partial pull (the ELO-sync root cause) is
	// impossible by construction.
	challongePerPage = 250
)

// newHTTPAPI builds the production Challonge client from the environment.
// It needs CHALLONGE_API_KEY (the Challonge account's v1 key, accepted by v2.1).
// With none set the adapter fails fast with a clear domain.ErrChallonge so an
// add never silently skips the real bracket (R6.3).
func newHTTPAPI() API {
	key := strings.TrimSpace(os.Getenv("CHALLONGE_API_KEY"))
	if key == "" {
		return &unconfiguredAPI{}
	}
	return &httpAPI{
		base: challongeEnvOr("CHALLONGE_BASE_URL", defaultChallongeBase),
		key:  key,
		hc:   &http.Client{Timeout: httpTimeout},
	}
}

func challongeEnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type unconfiguredAPI struct{}

func (unconfiguredAPI) CreateTournament(context.Context, CreateTournamentInput) (Tournament, error) {
	return Tournament{}, fmt.Errorf("Challonge not configured — set CHALLONGE_API_KEY: %w", domain.ErrChallonge)
}

func (unconfiguredAPI) ResolveTournament(context.Context, string) (Tournament, error) {
	return Tournament{}, fmt.Errorf("Challonge not configured — set CHALLONGE_API_KEY: %w", domain.ErrChallonge)
}

func (unconfiguredAPI) AddParticipant(context.Context, string, AddParticipantInput) (int64, error) {
	return 0, fmt.Errorf("Challonge not configured — set CHALLONGE_API_KEY: %w", domain.ErrChallonge)
}

func (unconfiguredAPI) ListParticipants(context.Context, string) ([]Participant, error) {
	return nil, fmt.Errorf("Challonge not configured — set CHALLONGE_API_KEY: %w", domain.ErrChallonge)
}

func (unconfiguredAPI) ListMatches(context.Context, string) ([]Match, error) {
	return nil, fmt.Errorf("Challonge not configured — set CHALLONGE_API_KEY: %w", domain.ErrChallonge)
}

// httpAPI talks to the Challonge v2.1 (JSON:API) REST API. Authentication uses
// the account's classic v1 API key via the documented headers (no OAuth).
type httpAPI struct {
	base string
	key  string
	hc   *http.Client
}

// chTournament carries the JSON:API tournament fields we persist.
type chTournament struct {
	Data struct {
		ID         string `json:"id"` // numeric id as a string in JSON:API
		Attributes struct {
			URL     string `json:"url"`                // slug
			FullURL string `json:"full_challonge_url"` // user-facing link
		} `json:"attributes"`
	} `json:"data"`
}

func (t chTournament) tournament() Tournament {
	link := strings.TrimSpace(t.Data.Attributes.FullURL)
	if link == "" && t.Data.Attributes.URL != "" {
		link = "https://challonge.com/" + t.Data.Attributes.URL
	}
	return Tournament{ID: t.Data.ID, URL: link}
}

// CreateTournament auto-creates the event's bracket as a Challonge two-stage
// tournament (round-robin group stage → double-elimination top cut; closed
// registration) — the format real Beytenzorg events use. url is omitted so
// Challonge generates a unique slug; we store the returned id + full URL.
func (c *httpAPI) CreateTournament(ctx context.Context, in CreateTournamentInput) (Tournament, error) {
	payload := map[string]any{
		"data": map[string]any{
			"type": "tournaments",
			"attributes": map[string]any{
				"name":                 in.Name,
				"tournament_type":      "double elimination",
				"registration_options": map[string]any{"open_signup": false},
				"group_stage_enabled":  true,
				"group_stage_options": map[string]any{
					"stage_type":                             "round robin",
					"group_size":                             twoStageGroupSize,
					"participant_count_to_advance_per_group": twoStageAdvancePerGroup,
					"rr_iterations":                          1,
					"ranked_by":                              "points scored",
				},
				"double_elimination_options": map[string]any{"split_participants": true},
				"match_options":              map[string]any{"consolation_matches_target_rank": 3},
			},
		},
	}
	var resp chTournament
	if err := c.do(ctx, http.MethodPost, "/tournaments", payload, &resp); err != nil {
		return Tournament{}, err
	}
	return resp.tournament(), nil
}

// ResolveTournament looks up an existing bracket by its Challonge id or url slug
// (used when an admin pre-linked an event before R6).
func (c *httpAPI) ResolveTournament(ctx context.Context, idOrSlug string) (Tournament, error) {
	var resp chTournament
	if err := c.do(ctx, http.MethodGet,
		"/tournaments/"+url.PathEscape(idOrSlug), nil, &resp); err != nil {
		return Tournament{}, err
	}
	return resp.tournament(), nil
}

// AddParticipant adds a player by name and returns the Challonge participant id
// (AC-R6.1 stores it on the registration). Email is intentionally NOT sent:
// Challonge v2.1 treats an email as an invitation ("(invitation pending)") and
// the player would not be an active bracket participant until they accept — our
// offline players are added directly by their username instead.
func (c *httpAPI) AddParticipant(ctx context.Context, tournamentID string, in AddParticipantInput) (int64, error) {
	payload := map[string]any{
		"data": map[string]any{
			"type":       "participants",
			"attributes": map[string]any{"name": in.Name},
		},
	}
	var resp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodPost,
		"/tournaments/"+url.PathEscape(tournamentID)+"/participants", payload, &resp); err != nil {
		return 0, err
	}
	return strconv.ParseInt(resp.Data.ID, 10, 64)
}

// ListParticipants pages over GET /participants and returns every participant
// with the round-robin group they were drawn into (R6.6). Group id is null for
// players not in a group (single-stage brackets).
func (c *httpAPI) ListParticipants(ctx context.Context, tournamentID string) ([]Participant, error) {
	var out []Participant
	for page := 1; ; page++ {
		var resp struct {
			Data []struct {
				ID         string `json:"id"`
				Attributes struct {
					Name    string `json:"name"`
					GroupID *int64 `json:"group_id"`
				} `json:"attributes"`
			} `json:"data"`
		}
		path := fmt.Sprintf("/tournaments/%s/participants?page=%d&per_page=%d",
			url.PathEscape(tournamentID), page, challongePerPage)
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Data {
			id, err := strconv.ParseInt(d.ID, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("decoding Challonge participant id %q: %v: %w", d.ID, err, domain.ErrChallonge)
			}
			out = append(out, Participant{ID: id, Name: d.Attributes.Name, GroupID: d.Attributes.GroupID})
		}
		if len(resp.Data) < challongePerPage {
			break
		}
	}
	return out, nil
}

// ListMatches pages over GET /matches until the list is exhausted and returns
// every match on the bracket — group stage and top cut together (R6.6). Player
// ids come from the player1/player2 relationships, with points_by_participant
// as the fallback (completed double-elimination matches expose only the latter).
func (c *httpAPI) ListMatches(ctx context.Context, tournamentID string) ([]Match, error) {
	var out []Match
	for page := 1; ; page++ {
		var resp struct {
			Data []struct {
				ID         string `json:"id"`
				Attributes struct {
					Round      int    `json:"round"`
					Identifier string `json:"identifier"`
					State      string `json:"state"`
					Scores     string `json:"scores"`
					// The bracket's own ordering (R10.2) — what the RP replay
					// folds newest-first.
					PlayOrder int64  `json:"suggested_play_order"`
					WinnerID  *int64 `json:"winner_id"`
					Points    []struct {
						ParticipantID int64 `json:"participant_id"`
					} `json:"points_by_participant"`
				} `json:"attributes"`
				Relationships struct {
					Player1 struct {
						Data *struct {
							ID string `json:"id"`
						} `json:"data"`
					} `json:"player1"`
					Player2 struct {
						Data *struct {
							ID string `json:"id"`
						} `json:"data"`
					} `json:"player2"`
				} `json:"relationships"`
			} `json:"data"`
		}
		path := fmt.Sprintf("/tournaments/%s/matches?page=%d&per_page=%d",
			url.PathEscape(tournamentID), page, challongePerPage)
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Data {
			m := Match{
				ID: d.ID, Round: d.Attributes.Round, Identifier: d.Attributes.Identifier,
				State: d.Attributes.State, Scores: d.Attributes.Scores,
				PlayOrder: d.Attributes.PlayOrder, WinnerID: d.Attributes.WinnerID,
			}
			if d.Relationships.Player1.Data != nil {
				if v := parseMatchPlayer(d.Relationships.Player1.Data.ID); v != nil {
					m.Player1ID = v
				}
			}
			if d.Relationships.Player2.Data != nil {
				if v := parseMatchPlayer(d.Relationships.Player2.Data.ID); v != nil {
					m.Player2ID = v
				}
			}
			// Completed DE matches drop player1/player2 relationships; their two
			// sides are recoverable from points_by_participant.
			if len(d.Attributes.Points) > 0 && m.Player1ID == nil {
				v := d.Attributes.Points[0].ParticipantID
				m.Player1ID = &v
			}
			if len(d.Attributes.Points) > 1 && m.Player2ID == nil {
				v := d.Attributes.Points[1].ParticipantID
				m.Player2ID = &v
			}
			out = append(out, m)
		}
		if len(resp.Data) < challongePerPage {
			break
		}
	}
	return out, nil
}

func parseMatchPlayer(id string) *int64 {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

// do performs one JSON:API round trip. Every non-2xx becomes a wrapped
// domain.ErrChallonge (the caller stays retryable — R6.3); error details are
// pulled from Challonge's {"errors":[{detail,status}]} envelope.
func (c *httpAPI) do(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization-Type", "v1")
	req.Header.Set("Authorization", c.key)
	req.Header.Set("Content-Type", "application/vnd.api+json")
	req.Header.Set("Accept", "application/json")

	res, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("requesting Challonge: %v: %w", err, domain.ErrChallonge)
	}
	data, readErr := io.ReadAll(res.Body)
	res.Body.Close()
	if readErr != nil {
		return fmt.Errorf("reading Challonge response: %v: %w", readErr, domain.ErrChallonge)
	}

	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if out != nil && len(data) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return fmt.Errorf("decoding Challonge response: %v: %w", err, domain.ErrChallonge)
			}
		}
		return nil
	}

	detail := errorDetail(data)
	if detail == "" {
		detail = res.Status
	}
	return fmt.Errorf("Challonge %s: %s: %w", res.Status, detail, domain.ErrChallonge)
}

// errorDetail flattens a Challonge JSON:API error document.
func errorDetail(data []byte) string {
	var doc struct {
		Errors []struct {
			Detail any    `json:"detail"`
			Title  string `json:"title"`
		} `json:"errors"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return strings.TrimSpace(string(data))
	}
	parts := make([]string, 0, len(doc.Errors))
	for _, e := range doc.Errors {
		switch d := e.Detail.(type) {
		case string:
			if d != "" {
				parts = append(parts, d)
			} else if e.Title != "" {
				parts = append(parts, e.Title)
			}
		case []any:
			for _, s := range d {
				if str, ok := s.(string); ok && str != "" {
					parts = append(parts, str)
				}
			}
		case map[string]any:
			for _, v := range d {
				if arr, ok := v.([]any); ok {
					for _, s := range arr {
						if str, ok := s.(string); ok && str != "" {
							parts = append(parts, str)
						}
					}
				}
			}
		}
	}
	return strings.Join(parts, "; ")
}
