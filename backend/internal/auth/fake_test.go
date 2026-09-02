package auth

import "context"

// fakeGoogle is a test double for googleVerifier (used by account_test.go).
type fakeGoogle struct {
	googleSub string
	email     string
}

func (f fakeGoogle) Verify(_ context.Context, _ string) (GoogleProfile, error) {
	sub, email := f.googleSub, f.email
	if sub == "" {
		sub = "google-default"
	}
	if email == "" {
		email = "default.user@gmail.com"
	}
	return GoogleProfile{Sub: sub, Email: email, Name: "Test User"}, nil
}
