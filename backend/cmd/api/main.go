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
	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/catalog"
	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/events"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/profile"
	"github.com/mahdiwafi/beytenzorg/backend/internal/ratingsync"
	"github.com/mahdiwafi/beytenzorg/backend/internal/registration"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

func main() {
	port := envOr("PORT", "8080")
	secret := envOr("TOKEN_SECRET", "dev-secret-change-me-in-production")

	ctx := context.Background()

	// Persistence: Postgres when DATABASE_URL is set, otherwise in-memory (dev/tests).
	var st store.Store
	if dbURL := os.Getenv("DATABASE_URL"); dbURL != "" {
		pg, err := store.NewPostgres(ctx, dbURL)
		if err != nil {
			log.Fatalf("postgres: %v", err)
		}
		defer pg.Close()
		st = pg
		log.Printf("using postgres persistence")
	} else {
		st = store.NewMemoryStore()
		log.Printf("using in-memory persistence (set DATABASE_URL for postgres)")
	}

	// Seed the initial Beyblade X catalog (R7.2). Idempotent; never touches
	// entries an admin has created or disabled.
	if err := catalog.Seed(ctx, st); err != nil {
		log.Fatalf("seed catalog: %v", err)
	}
	// Then retire the pre-scrape English blade names a re-seed can never remove
	// (R7.4/D50): without this a database older than the scrape shows both
	// "Dagger Dran" and "DranDagger".
	if err := catalog.RetireLegacy(ctx, st); err != nil {
		log.Fatalf("retire legacy catalog names: %v", err)
	}

	issuer := auth.NewTokenIssuer([]byte(secret), 24*time.Hour)
	authSvc := auth.NewAccountService(st, issuer, nil, auth.Config{BootstrapAdmin: true})
	eventsSvc := events.NewService(st)
	// Give a join code (R2.4) to any event created before the column existed, so
	// every event has a share link. Idempotent; existing codes are never re-rolled.
	if err := eventsSvc.BackfillJoinCodes(ctx); err != nil {
		log.Fatalf("backfill join codes: %v", err)
	}
	regSvc := registration.NewService(st)
	checkSvc := checkin.NewService(st)                                // WhatsApp adapter stays mock (D8) until credentials exist
	bracketSvc := bracket.NewService(st)                              // Challonge v2.1 via CHALLONGE_API_KEY + CHALLONGE_COMMUNITY (Authorization-Type: v1); unset -> clear retryable error (R6.3/D56)
	standingsSvc := standings.NewService(st)                          // R9 leaderboard: season Rank Points + percentile bands
	ratingSync := ratingsync.NewService(st, bracketSvc, standingsSvc) // R10 Challonge results -> RP
	profileSvc := profile.NewService(st, standingsSvc)                // R11 profile, match history, avatar
	srv := api.NewServer(authSvc, eventsSvc, regSvc, checkSvc, bracketSvc, standingsSvc, ratingSync, profileSvc)

	addr := ":" + port
	log.Printf("beytenzorg api listening on %s", addr)
	if err := http.ListenAndServe(addr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
