package bracket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

	// challongePerPage caps each paged list request. The endpoint never returns
	// more than per_page items, so R6.6 keeps paging until a short page proves
	// the list is exhausted — a partial pull (the ELO-sync root cause) is
	// impossible by construction.
	challongePerPage = 250
)

// newHTTPAPI builds the production Challonge client from the environment. It
// needs both CHALLONGE_API_KEY (the Challonge account's v1 key, accepted by
// v2.1) and CHALLONGE_COMMUNITY (the club's community permalink — D56: a
// community tournament is only reachable under /communities/<permalink>/…, so
// without it nothing could be addressed). Missing either one makes the adapter
// fail fast with a clear domain.ErrChallonge that names what is missing, so an
// add never silently skips the real bracket (R6.3).
func newHTTPAPI() API {
	key := strings.TrimSpace(os.Getenv("CHALLONGE_API_KEY"))
	community := strings.TrimSpace(os.Getenv("CHALLONGE_COMMUNITY"))
	var missing []string
	if key == "" {
		missing = append(missing, "CHALLONGE_API_KEY")
	}
	if community == "" {
		missing = append(missing, "CHALLONGE_COMMUNITY")
	}
	if len(missing) > 0 {
		return unconfiguredAPI{missing: strings.Join(missing, ", ")}
	}
	return &httpAPI{
		base:      challongeEnvOr("CHALLONGE_BASE_URL", defaultChallongeBase),
		key:       key,
		community: community,
		hc:        &http.Client{Timeout: httpTimeout},
	}
}

// ErrParticipantExists reports the one Challonge rejection the app can recover
// from: the participant name is already on the bracket (422, "has already been
// taken"). That happens when an earlier add reached Challonge but the app could
// not record the participant id, or when the desk created the entry by hand.
// The service adopts the existing participant instead of failing the sync
// forever (D104).
var ErrParticipantExists = errors.New("participant is already in the bracket")

func challongeEnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type unconfiguredAPI struct{ missing string }

func (u unconfiguredAPI) err() error {
	return fmt.Errorf("Challonge not configured — set %s: %w", u.missing, domain.ErrChallonge)
}

func (u unconfiguredAPI) ResolveTournament(context.Context, string) (Tournament, error) {
	return Tournament{}, u.err()
}

func (u unconfiguredAPI) AddParticipant(context.Context, string, AddParticipantInput) (int64, error) {
	return 0, u.err()
}

func (u unconfiguredAPI) UpdateParticipant(context.Context, string, int64, string) error {
	return u.err()
}

func (u unconfiguredAPI) ListParticipants(context.Context, string) ([]Participant, error) {
	return nil, u.err()
}

func (u unconfiguredAPI) ListMatches(context.Context, string) ([]Match, error) {
	return nil, u.err()
}

// httpAPI talks to the Challonge v2.1 (JSON:API) REST API. Authentication uses
// the account's classic v1 API key via the documented headers (no OAuth), and
// every bracket is addressed **inside the club's community** (D56): a community
// tournament only exists under /communities/<permalink>/tournaments/…, so the
// plain /tournaments/{id} path 404s.
type httpAPI struct {
	base      string
	key       string
	community string
	hc        *http.Client
}

// tournamentPath addresses one tournament inside the community. idOrSlug is
// either Challonge's numeric id (what we store) or the url slug an admin typed.
func (c *httpAPI) tournamentPath(idOrSlug string) string {
	return "/communities/" + url.PathEscape(c.community) + "/tournaments/" + url.PathEscape(idOrSlug)
}

// chTournament carries the JSON:API tournament fields we persist.
type chTournament struct {
	Data struct {
		ID         string `json:"id"` // numeric id as a string in JSON:API
		Attributes struct {
			URL     string `json:"url"`                // slug
			FullURL string `json:"full_challonge_url"` // user-facing link
			// The group half's format. Stage classification needs it because
			// Challonge's match payload has no stage id (D106).
			GroupStageEnabled bool `json:"group_stage_enabled"`
			GroupStageOptions struct {
				StageType    string `json:"stage_type"`    // "swiss" or a round robin
				SwissRounds  int    `json:"swiss_rounds"`  // Swiss only
				RRIterations int    `json:"rr_iterations"` // round robin only
			} `json:"group_stage_options"`
		} `json:"attributes"`
	} `json:"data"`
}

func (t chTournament) tournament() Tournament {
	link := strings.TrimSpace(t.Data.Attributes.FullURL)
	if link == "" && t.Data.Attributes.URL != "" {
		link = "https://challonge.com/" + t.Data.Attributes.URL
	}
	tour := Tournament{ID: t.Data.ID, URL: link}
	if t.Data.Attributes.GroupStageEnabled {
		opts := t.Data.Attributes.GroupStageOptions
		tour.GroupStage = &GroupStage{
			StageType:    opts.StageType,
			SwissRounds:  opts.SwissRounds,
			RRIterations: opts.RRIterations,
		}
	}
	return tour
}

// ResolveTournament looks up the bracket the admin linked to the event — by its
// Challonge id or url slug — inside the club's community (D56).
func (c *httpAPI) ResolveTournament(ctx context.Context, idOrSlug string) (Tournament, error) {
	var resp chTournament
	if err := c.do(ctx, http.MethodGet, c.tournamentPath(idOrSlug), nil, &resp); err != nil {
		return Tournament{}, err
	}
	return resp.tournament(), nil
}

// AddParticipant adds a player by name and returns the Challonge participant id
// (AC-R6.1 stores it on the registration). The name is the player's **app
// username** — the only name the app knows (D56). Email is intentionally NOT
// sent: Challonge v2.1 treats an email as an invitation ("(invitation
// pending)") and the player would not be an active bracket participant until
// they accept; our offline players are added directly instead.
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
	if err := c.do(ctx, http.MethodPost, c.tournamentPath(tournamentID)+"/participants", payload, &resp); err != nil {
		if isDuplicateParticipant(err) {
			// Keep the original Challonge detail and ErrChallonge reachable, and
			// add the sentinel the service recovers from (D104).
			return 0, fmt.Errorf("%w: %w", err, ErrParticipantExists)
		}
		return 0, err
	}
	return strconv.ParseInt(resp.Data.ID, 10, 64)
}

// UpdateParticipant renames one participant (PUT /participants/{id}). Only the
// name changes; the id stays the same, which is what keeps the RP link intact.
func (c *httpAPI) UpdateParticipant(ctx context.Context, tournamentID string, participantID int64, name string) error {
	id := strconv.FormatInt(participantID, 10)
	payload := map[string]any{
		"data": map[string]any{
			"type":       "participants",
			"id":         id,
			"attributes": map[string]any{"name": name},
		},
	}
	return c.do(ctx, http.MethodPut, c.tournamentPath(tournamentID)+"/participants/"+id, payload, nil)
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
		path := fmt.Sprintf("%s/participants?page=%d&per_page=%d",
			c.tournamentPath(tournamentID), page, challongePerPage)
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
					// Challonge's own draw flag (R10.4).
					Tie bool `json:"tie"`
					// When the bracket recorded the result (R9.5/R11.2). Challonge
					// writes updated_at on every change, so for a finished match it
					// is the closest thing to "when this game was played".
					Timestamps struct {
						UpdatedAt string `json:"updated_at"`
					} `json:"timestamps"`
					Points []struct {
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
		path := fmt.Sprintf("%s/matches?page=%d&per_page=%d",
			c.tournamentPath(tournamentID), page, challongePerPage)
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, err
		}
		for _, d := range resp.Data {
			m := Match{
				ID: d.ID, Round: d.Attributes.Round, Identifier: d.Attributes.Identifier,
				State: d.Attributes.State, Scores: d.Attributes.Scores,
				PlayOrder: d.Attributes.PlayOrder, WinnerID: d.Attributes.WinnerID,
				Tie: d.Attributes.Tie, PlayedAt: parseBracketTime(d.Attributes.Timestamps.UpdatedAt),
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

// parseBracketTime reads a Challonge RFC 3339 timestamp (it carries fractional
// seconds, e.g. "2026-10-17T07:20:47.775Z"). An absent or unreadable value is
// nil — the row then falls back to play order, which is how rows recorded
// before timestamps existed still sort deterministically (R11.2).
func parseBracketTime(s string) *time.Time {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

// do performs one JSON:API round trip. Every non-2xx becomes a wrapped
// domain.ErrChallonge (the caller stays retryable — R6.3); error details are
// pulled from Challonge's {"errors":[{detail,status}]} envelope.
func (c *httpAPI) do(ctx context.Context, method, path string, payload any, out any) error {
	var buf []byte
	if payload != nil {
		var err error
		if buf, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	// Challonge is a third party and answers the odd 429/5xx under load. The
	// bracket reader only makes idempotent GETs, so a short retry costs little
	// and saves an admin a failed sync (R10). A write is never retried: a
	// timed-out participant add must not be repeated blindly.
	retries := 0
	if method == http.MethodGet {
		retries = 2
	}

	var res *http.Response
	var data []byte
	for attempt := 0; ; attempt++ {
		var body io.Reader
		if buf != nil {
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

		res, err = c.hc.Do(req)
		if err != nil {
			if attempt < retries && ctx.Err() == nil {
				sleepBeforeRetry(ctx, attempt)
				continue
			}
			return fmt.Errorf("requesting Challonge: %v: %w", err, domain.ErrChallonge)
		}
		data, err = io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return fmt.Errorf("reading Challonge response: %v: %w", err, domain.ErrChallonge)
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			if out != nil && len(data) > 0 {
				if err := json.Unmarshal(data, out); err != nil {
					return fmt.Errorf("decoding Challonge response: %v: %w", err, domain.ErrChallonge)
				}
			}
			return nil
		}
		if attempt >= retries || !retryableStatus(res.StatusCode) {
			break
		}
		sleepBeforeRetry(ctx, attempt)
	}

	detail := errorDetail(data)
	if detail == "" {
		detail = res.Status
	}
	return fmt.Errorf("%w: %w", &challongeStatusError{
		status: res.StatusCode, statusText: res.Status, detail: detail,
	}, domain.ErrChallonge)
}

// challongeStatusError keeps the HTTP status and flattened detail of a non-2xx
// so one caller can classify a specific rejection without matching on prose.
// Its message is the same "Challonge <status>: <detail>" every caller saw, and
// it still wraps domain.ErrChallonge.
type challongeStatusError struct {
	status     int
	statusText string
	detail     string
}

func (e *challongeStatusError) Error() string {
	detail := e.detail
	if detail == "" {
		detail = e.statusText
	}
	return fmt.Sprintf("Challonge %s: %s", e.statusText, detail)
}

// isDuplicateParticipant recognises Challonge's 422 "has already been taken"
// answer to a participant add. Only that status and wording qualify, so an
// unrelated 422 stays a plain failure.
func isDuplicateParticipant(err error) bool {
	var se *challongeStatusError
	if !errors.As(err, &se) || se.status != http.StatusUnprocessableEntity {
		return false
	}
	detail := strings.ToLower(se.detail)
	return strings.Contains(detail, "already been taken") || strings.Contains(detail, "already taken")
}

// retryableStatus is the transient half of Challonge's error surface: rate
// limiting and the gateway/server errors, never a 4xx that says the request
// itself is wrong.
func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// sleepBeforeRetry waits a short increasing interval (300ms, then 600ms) unless
// the caller's context is cancelled. The retry loop checks ctx after waking.
func sleepBeforeRetry(ctx context.Context, attempt int) {
	select {
	case <-ctx.Done():
	case <-time.After(time.Duration(attempt+1) * 300 * time.Millisecond):
	}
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
