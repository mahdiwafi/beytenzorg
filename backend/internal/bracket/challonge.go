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
	"sync"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

const (
	// defaultChallongeBase is the Challonge v2 REST API base (SPEC D4).
	defaultChallongeBase = "https://api.challonge.com/v2.1"
	// defaultOAuthTokenURL is where a client id + client secret are exchanged
	// for the Bearer access token used on every v2 request.
	defaultOAuthTokenURL = "https://api.challonge.com/oauth/token"
	httpTimeout          = 20 * time.Second
)

// newHTTPAPI builds the production Challonge v2 client from the environment.
// v2 is OAuth2 (not the v1 API key): either CHALLONGE_CLIENT_ID +
// CHALLONGE_CLIENT_SECRET (exchanged for an access token), or a ready-made
// CHALLONGE_ACCESS_TOKEN. With none of those the adapter fails fast with a
// clear domain.ErrChallonge so an add never silently skips the bracket (R6.3).
func newHTTPAPI() API {
	clientID := strings.TrimSpace(os.Getenv("CHALLONGE_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("CHALLONGE_CLIENT_SECRET"))
	if clientID != "" && clientSecret != "" {
		return &httpAPI{
			base: challongeEnvOr("CHALLONGE_BASE_URL", defaultChallongeBase),
			hc:   &http.Client{Timeout: httpTimeout},
			tok: &oauthTokenSource{
				clientID:     clientID,
				clientSecret: clientSecret,
				tokenURL:     challongeEnvOr("CHALLONGE_TOKEN_URL", defaultOAuthTokenURL),
				hc:           &http.Client{Timeout: httpTimeout},
			},
		}
	}
	if token := strings.TrimSpace(os.Getenv("CHALLONGE_ACCESS_TOKEN")); token != "" {
		return &httpAPI{
			base: challongeEnvOr("CHALLONGE_BASE_URL", defaultChallongeBase),
			hc:   &http.Client{Timeout: httpTimeout},
			tok:  &staticTokenSource{access: token},
		}
	}
	return &unconfiguredAPI{}
}

func challongeEnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type unconfiguredAPI struct{}

func (unconfiguredAPI) CreateTournament(context.Context, CreateTournamentInput) (Tournament, error) {
	return Tournament{}, fmt.Errorf("Challonge not configured — set CHALLONGE_CLIENT_ID + CHALLONGE_CLIENT_SECRET (or CHALLONGE_ACCESS_TOKEN): %w", domain.ErrChallonge)
}

func (unconfiguredAPI) ResolveTournament(context.Context, string) (Tournament, error) {
	return Tournament{}, fmt.Errorf("Challonge not configured — set CHALLONGE_CLIENT_ID + CHALLONGE_CLIENT_SECRET (or CHALLONGE_ACCESS_TOKEN): %w", domain.ErrChallonge)
}

func (unconfiguredAPI) AddParticipant(context.Context, string, AddParticipantInput) (int64, error) {
	return 0, fmt.Errorf("Challonge not configured — set CHALLONGE_CLIENT_ID + CHALLONGE_CLIENT_SECRET (or CHALLONGE_ACCESS_TOKEN): %w", domain.ErrChallonge)
}

// tokenSource supplies the Bearer access token for v2 requests.
type tokenSource interface {
	// token returns a valid access token, fetching/refreshing as needed.
	token(ctx context.Context) (string, error)
	// invalidate drops a cached token (used to force one refresh after a 401).
	invalidate()
}

// staticTokenSource is for a ready-made access token (CHALLONGE_ACCESS_TOKEN).
type staticTokenSource struct{ access string }

func (s *staticTokenSource) token(context.Context) (string, error) { return s.access, nil }
func (s *staticTokenSource) invalidate()                           {}

// oauthTokenSource exchanges a client id + client secret for an access token
// (OAuth2 client-credentials grant) and caches it.
type oauthTokenSource struct {
	clientID     string
	clientSecret string
	tokenURL     string
	hc           *http.Client

	mu      sync.Mutex
	access  string
	expires time.Time
}

type oauthTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

func (s *oauthTokenSource) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.access != "" && time.Now().Before(s.expires) {
		return s.access, nil
	}

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", s.clientID)
	form.Set("client_secret", s.clientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	res, err := s.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("Challonge token request: %v: %w", err, domain.ErrChallonge)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("reading Challonge token response: %v: %w", err, domain.ErrChallonge)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("Challonge token request %s: %s: %w", res.Status, tokenErrorDetail(data), domain.ErrChallonge)
	}
	var tok oauthTokenResponse
	if err := json.Unmarshal(data, &tok); err != nil {
		return "", fmt.Errorf("decoding Challonge token response: %v: %w", err, domain.ErrChallonge)
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("Challonge token response had no access_token: %w", domain.ErrChallonge)
	}
	s.access = tok.AccessToken
	// Tokens are short-lived; default to 1h when expires_in is missing.
	ttl := tok.ExpiresIn
	if ttl <= 0 {
		ttl = 3600
	}
	s.expires = time.Now().Add(time.Duration(ttl) * time.Second)
	return s.access, nil
}

func (s *oauthTokenSource) invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = ""
	s.expires = time.Time{}
}

func tokenErrorDetail(data []byte) string {
	var b struct {
		Errors []string `json:"errors"`
	}
	if json.Unmarshal(data, &b) == nil && len(b.Errors) > 0 {
		return strings.Join(b.Errors, "; ")
	}
	var o struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(data, &o) == nil && o.Error != "" {
		if o.ErrorDescription != "" {
			return o.Error + ": " + o.ErrorDescription
		}
		return o.Error
	}
	return ""
}

// httpAPI talks to the Challonge v2 REST API with a Bearer access token.
type httpAPI struct {
	base string
	hc   *http.Client
	tok  tokenSource
}

type chTournament struct {
	ID      int64  `json:"id"`
	URL     string `json:"url"`
	FullURL string `json:"full_challonge_url"`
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

// do performs one authenticated JSON round trip. A 401 invalidates the cached
// token and retries once (the OAuth access token may have expired).
func (c *httpAPI) do(ctx context.Context, method, path string, payload any, out any) error {
	for attempt := 0; ; attempt++ {
		token, err := c.tok.token(ctx)
		if err != nil {
			return err
		}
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
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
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

		// One refresh-and-retry after an expired-token 401.
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.tok.invalidate()
			continue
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
}
