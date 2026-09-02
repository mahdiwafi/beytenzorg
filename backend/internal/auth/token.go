package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// Claims are the verified contents of a session token.
type Claims struct {
	Subject   string `json:"sub"`
	Email     string `json:"email"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	ExpiresAt int64  `json:"exp"`
}

// TokenIssuer mints and verifies session tokens.
type TokenIssuer interface {
	Issue(userID, email, username string, role domain.Role) (string, error)
	Verify(token string) (Claims, error)
}

// hmacTokenIssuer signs HS256-style tokens with a shared secret.
// (Kept dependency-free for the MVP; can be swapped for a JWT library later.)
type hmacTokenIssuer struct {
	secret []byte
	ttl    time.Duration
}

func newHMACTokenIssuer(secret []byte, ttl time.Duration) *hmacTokenIssuer {
	return &hmacTokenIssuer{secret: secret, ttl: ttl}
}

func b64(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func (t *hmacTokenIssuer) sign(header, payload string) []byte {
	mac := hmac.New(sha256.New, t.secret)
	mac.Write([]byte(header + "." + payload))
	return mac.Sum(nil)
}

func (t *hmacTokenIssuer) Issue(userID, email, username string, role domain.Role) (string, error) {
	header := b64([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadJSON, err := json.Marshal(Claims{
		Subject: userID, Email: email, Username: username, Role: string(role),
		ExpiresAt: time.Now().Add(t.ttl).Unix(),
	})
	if err != nil {
		return "", err
	}
	payload := b64(payloadJSON)
	return fmt.Sprintf("%s.%s.%s", header, payload, b64(t.sign(header, payload))), nil
}

func (t *hmacTokenIssuer) Verify(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("malformed token")
	}
	header, payload, sig := parts[0], parts[1], parts[2]
	expected := b64(t.sign(header, payload))
	if !hmac.Equal([]byte(expected), []byte(sig)) {
		return Claims{}, errors.New("invalid token signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return Claims{}, errors.New("invalid token payload")
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return Claims{}, errors.New("invalid token claims")
	}
	if c.ExpiresAt < time.Now().Unix() {
		return Claims{}, errors.New("token expired")
	}
	if c.Subject == "" {
		return Claims{}, errors.New("token missing subject")
	}
	return c, nil
}
