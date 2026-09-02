package auth

import "context"

// GoogleProfile is the verified identity returned by the Google verifier.
type GoogleProfile struct {
	Sub   string
	Email string
	Name  string
}

// googleVerifier exchanges an authorization code for a verified Google profile.
// Production uses the Google OAuth2 userinfo endpoint; tests supply a fake.
type googleVerifier interface {
	Verify(ctx context.Context, code string) (GoogleProfile, error)
}
