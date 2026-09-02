// Command api runs the Beytenzorg backend HTTP server.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/api"
	"github.com/mahdiwafi/beytenzorg/backend/internal/auth"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
)

func main() {
	port := envOr("PORT", "8080")
	secret := envOr("TOKEN_SECRET", "dev-secret-change-me-in-production")
	addr := ":" + port

	st := store.NewMemoryStore()
	issuer := auth.NewTokenIssuer([]byte(secret), 24*time.Hour)
	svc := auth.NewAccountService(st, issuer, nil, auth.Config{BootstrapAdmin: true})
	srv := api.NewServer(svc)

	log.Printf("beytenzorg api listening on %s", addr)
	if err := http.ListenAndServe(addr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
	_ = context.Background
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
