package auth

import (
	"context"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// NewTokenIssuer builds the production HS256 token issuer.
func NewTokenIssuer(secret []byte, ttl time.Duration) TokenIssuer {
	return newHMACTokenIssuer(secret, ttl)
}

// VerifyToken validates a session token and returns its claims.
func (s *AccountService) VerifyToken(token string) (Claims, error) {
	return s.tokens.Verify(token)
}

// noopGoogle returns an error until real Google OAuth credentials are configured.
type noopGoogle struct{}

func (noopGoogle) Verify(_ context.Context, _ string) (GoogleProfile, error) {
	return GoogleProfile{}, domain.ErrGoogleMismatch
}
