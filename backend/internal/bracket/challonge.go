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
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

const (
	// defaultChallongeBase is the Challonge v2 REST API base (SPEC D4).
	defaultChallongeBase = "https://api.challonge.com/v2.1"
	httpTimeout          = 20 * time.Second
)

// newHTTPAPI builds the production Challonge v2 client from the environment.
// Without CHALLONGE_API_KEY it returns an adapter that fails with a clear
// domain.ErrChallonge so registrations never silently skip the bracket (R6.3).
func newHTTPAPI() API {
	key := os.Getenv("CHALLONGE_API_KEY")
	if strings.TrimSpace(key) == "" {
		return &unconfiguredAPI{}
	}
	return &httpAPI{
		key:  strings.TrimSpace(key),
		base: strings.TrimRight(challongeEnvOr("CHALLONGE_BASE_URL", defaultChallongeBase), "/"),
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
	return Tournament{}, fmt.Errorf("CHALLONGE_API_KEY is not set: %w", domain.ErrChallonge)
}

func (unconfiguredAPI) ResolveTournament(context.Context, string) (Tournament, error) {
	return Tournament{}, fmt.Errorf("CHALLONGE_API_KEY is not set: %w", domain.ErrChallonge)
}

func (unconfiguredAPI) AddParticipant(context.Context, string, AddParticipantInput) (int64, error) {
	return 0, fmt.Errorf("CHALLONGE_API_KEY is not set: %w", domain.ErrChallonge)
}

// httpAPI talks to the Challonge v2 REST API with an API key.
type httpAPI struct {
	key  string
	base string
	hc   *http.Client
}

type chTournament struct {
	ID      int64  `json:"id"`
	URL     string `json:"url"`
	FullURL string `json:"full_challonge_url"`
	State   string `json:"state"`
	Type    string `json:"tournament_type"`
}

type chParticipant struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// CreateTournament auto-creates a round-robin bracket with public registration
// closed (admins add every participant).
func (c *httpAPI) CreateTournament(ctx context.Context, in CreateTournamentInput) (Tournament, error) {
	payload := map[string]any{
		"tournament": map[string]any{
			"name":              in.Name,
			"tournament_type":   in.TournamentType,
			"registration_type": in.RegistrationType,
			"url":               in.URL,
		},
	}
	var resp struct {
		Tournament chTournament `json:"tournament"`
	}
	if err := c.do(ctx, http.MethodPost, "/tournaments.json", payload, &resp); err != nil {
		return Tournament{}, err
	}
	return c.tournament(resp.Tournament), nil
}

// ResolveTournament looks up an existing bracket by its Challonge id or url slug.
func (c *httpAPI) ResolveTournament(ctx context.Context, idOrSlug string) (Tournament, error) {
	var resp struct {
		Tournament chTournament `json:"tournament"`
	}
	if err := c.do(ctx, http.MethodGet,
		"/tournaments/"+url.PathEscape(idOrSlug)+".json", nil, &resp); err != nil {
		return Tournament{}, err
	}
	return c.tournament(resp.Tournament), nil
}

// AddParticipant adds a player by username + email and returns the Challonge
// participant id (AC-R6.1 stores it on the registration).
func (c *httpAPI) AddParticipant(ctx context.Context, tournamentID string, in AddParticipantInput) (int64, error) {
	payload := map[string]any{
		"participant": map[string]any{
			"name":  in.Name,
			"email": in.Email,
		},
	}
	var resp struct {
		Participant chParticipant `json:"participant"`
	}
	if err := c.do(ctx, http.MethodPost,
		"/tournaments/"+url.PathEscape(tournamentID)+"/participants.json", payload, &resp); err != nil {
		return 0, err
	}
	return resp.Participant.ID, nil
}

// tournament prefers the API's full URL; falls back to a challonge.com link
// built from the returned slug so the event always has a clickable bracket.
func (c *httpAPI) tournament(t chTournament) Tournament {
	link := strings.TrimSpace(t.FullURL)
	if link == "" && t.URL != "" {
		link = "https://challonge.com/" + t.URL
	}
	return Tournament{ID: fmt.Sprintf("%d", t.ID), URL: link}
}

// do performs one authenticated JSON round trip. Non-2xx responses are decoded
// (Challonge returns {"errors":[...]}) and returned as domain.ErrChallonge.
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
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	res, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("requesting Challonge: %v: %w", err, domain.ErrChallonge)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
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

	var errBody struct {
		Errors []string `json:"errors"`
	}
	detail := res.Status
	if json.Unmarshal(data, &errBody) == nil && len(errBody.Errors) > 0 {
		detail = strings.Join(errBody.Errors, "; ")
	}
	return fmt.Errorf("Challonge %s: %s: %w", res.Status, detail, domain.ErrChallonge)
}
