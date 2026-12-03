// Package api exposes the Go domain over HTTP.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/auth"
	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/checkin"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/events"
	"github.com/mahdiwafi/beytenzorg/backend/internal/family"
	"github.com/mahdiwafi/beytenzorg/backend/internal/profile"
	"github.com/mahdiwafi/beytenzorg/backend/internal/ratelimit"
	"github.com/mahdiwafi/beytenzorg/backend/internal/ratingsync"
	"github.com/mahdiwafi/beytenzorg/backend/internal/registration"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// Server holds handlers' dependencies.
type Server struct {
	authSvc      *auth.AccountService
	eventsSvc    *events.Service
	regSvc       *registration.Service
	checkSvc     *checkin.Service
	bracketSvc   *bracket.Service
	standingsSvc *standings.Service
	ratingSync   *ratingsync.Service
	profileSvc   *profile.Service
	familySvc    *family.Service
	// boards memoizes the rendered leaderboard per season (R9.6/D59).
	boards *boardCache
	// limiter bounds the unauthenticated endpoints a bot hammers (R1.8/D60).
	limiter *ratelimit.Limiter
}

// NewServer wires the HTTP handlers.
func NewServer(authSvc *auth.AccountService, eventsSvc *events.Service, regSvc *registration.Service, checkSvc *checkin.Service, bracketSvc *bracket.Service, standingsSvc *standings.Service, ratingSync *ratingsync.Service, profileSvc *profile.Service, familySvc *family.Service) *Server {
	return &Server{
		authSvc: authSvc, eventsSvc: eventsSvc, regSvc: regSvc, checkSvc: checkSvc,
		bracketSvc: bracketSvc, standingsSvc: standingsSvc, ratingSync: ratingSync,
		profileSvc: profileSvc, familySvc: familySvc, boards: newBoardCache(),
		limiter: ratelimit.New(rateLimitPerMinute, time.Minute),
	}
}

// rateLimitPerMinute is how many unauthenticated attempts one IP gets in a
// minute on register/login/reset (R1.8). Ten is the balance: a person mistyping
// a password a few times never notices it, and a script brute-forcing accounts
// is stopped cold. It is a per-key bucket, so each IP has its own ten.
const rateLimitPerMinute = 10

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	// R1 auth. The endpoints a stranger can reach without a token are
	// rate-limited per IP (R1.8/D60). Google's code exchange is shelved (D110)
	// — the production service is built with a no-op verifier — but the route
	// and its limit stay, so re-enabling it never opens an unthrottled door.
	mux.HandleFunc("POST /api/auth/register", s.limited("register", s.handleRegister))
	mux.HandleFunc("POST /api/auth/login", s.limited("login", s.handleLogin))
	mux.HandleFunc("POST /api/auth/google", s.limited("google", s.handleGoogleLogin))
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleMe))
	// R1.7 password recovery (no email service: ask → admin issues → change).
	mux.HandleFunc("POST /api/auth/password-reset/request", s.limited("reset", s.handlePasswordResetRequest))
	mux.HandleFunc("POST /api/me/password", s.requireAuth(s.handleChangePassword))
	// R1.6 user administration — an existing admin grants the role in-app.
	mux.HandleFunc("GET /api/admin/users", s.requireAdmin(s.handleListUsers))
	mux.HandleFunc("PATCH /api/admin/users/{id}", s.requireAdmin(s.handlePatchUser))
	mux.HandleFunc("POST /api/admin/users/{id}/reset-password", s.requireAdmin(s.handleIssuePasswordReset))

	// R2 seasons & events
	mux.HandleFunc("POST /api/seasons", s.requireAdmin(s.handleCreateSeason))
	// D76 — the season list backs the signed-in board dropdown. It is not part
	// of the public surface: a visitor sees the latest board and no history.
	mux.HandleFunc("GET /api/seasons", s.requireAuth(s.handleListSeasons))
	mux.HandleFunc("POST /api/events", s.requireAdmin(s.handleCreateEvent))
	mux.HandleFunc("PATCH /api/events/{id}", s.requireAdmin(s.handleUpdateEvent))
	mux.HandleFunc("GET /api/events", s.handleListEvents)
	// R2.4 — the join code resolves publicly: the QR carries the code and
	// nothing else, so the person who scans it has no account yet. The path is
	// /api/join/{code}, not /api/events/join/{code}: under Go's 1.22 mux the
	// latter overlaps /api/events/{id}/matches on "/api/events/join/matches"
	// with neither more specific, which panics at routing time.
	mux.HandleFunc("GET /api/join/{code}", s.handleResolveJoinCode)
	// D87 — the desk can see the event list (to open a queue) but does not
	// administer events; the lifecycle buttons stay admin-only.
	mux.HandleFunc("GET /api/admin/events", s.requireStaff(s.handleListAllEvents))
	// R9.7/D77 — the season the public board and default reads show.
	mux.HandleFunc("GET /api/admin/settings", s.requireAdmin(s.handleAdminSettings))
	mux.HandleFunc("PUT /api/admin/settings", s.requireAdmin(s.handleSetAdminSettings))

	// R3 registration + proof
	mux.HandleFunc("POST /api/events/{id}/register", s.requireAuth(s.handleRegisterForEvent))
	mux.HandleFunc("GET /api/me/registrations", s.requireAuth(s.handleMyRegistrations))
	mux.HandleFunc("GET /api/me/registrations/{id}", s.requireAuth(s.handleMyRegistration))
	// D99 — the player flags themselves as arriving late, on the event day only.
	mux.HandleFunc("POST /api/registrations/{id}/arriving-late", s.requireAuth(s.handleMarkArrivingLate))
	mux.HandleFunc("POST /api/registrations/{id}/at-desk", s.requireAuth(s.handleMarkAtDesk))
	mux.HandleFunc("POST /api/registrations/{id}/cancel", s.requireAuth(s.handleCancelRegistration))

	// R15/D108 — family settings, invitations and admin review. The preview is
	// public because the shared link may be opened before sign-in; accepting is
	// authenticated and the raw token is never accepted from a body.
	mux.HandleFunc("GET /api/family", s.requireAuth(s.handleFamily))
	mux.HandleFunc("POST /api/family", s.requireAuth(s.handleCreateFamily))
	mux.HandleFunc("DELETE /api/family", s.requireAuth(s.handleDisbandFamily))
	mux.HandleFunc("DELETE /api/family/membership", s.requireAuth(s.handleLeaveFamily))
	mux.HandleFunc("DELETE /api/family/members/{id}", s.requireAuth(s.handleRemoveFamilyMember))
	mux.HandleFunc("POST /api/family/invites", s.requireAuth(s.handleCreateFamilyInvite))
	mux.HandleFunc("GET /api/family/invites/{token}", s.handleFamilyInvitePreview)
	mux.HandleFunc("POST /api/family/invites/{token}/accept", s.requireAuth(s.handleAcceptFamilyInvite))
	mux.HandleFunc("POST /api/family/submit", s.requireAuth(s.handleSubmitFamily))
	mux.HandleFunc("POST /api/family/submit-update", s.requireAuth(s.handleSubmitFamilyUpdate))
	mux.HandleFunc("GET /api/family/registrations", s.requireAuth(s.handleFamilyRegistrations))
	mux.HandleFunc("GET /api/admin/families", s.requireAdmin(s.handleAdminFamilies))
	mux.HandleFunc("POST /api/admin/families/{id}/approve", s.requireAdmin(s.handleApproveFamily))
	mux.HandleFunc("POST /api/admin/families/{id}/reject", s.requireAdmin(s.handleRejectFamily))

	// R4 bey parts + deck photo submission (D18: one photo per deck, not per bey)
	mux.HandleFunc("POST /api/registrations/{id}/beys", s.requireAuth(s.handleSubmitBey))
	mux.HandleFunc("GET /api/registrations/{id}/beys", s.requireAuth(s.handleMyBeys))
	mux.HandleFunc("DELETE /api/registrations/{id}/beys/{beyID}", s.requireAuth(s.handleDeleteBey))
	mux.HandleFunc("POST /api/registrations/{id}/deck-photo", s.requireAuth(s.handleUploadDeckPhoto))
	mux.HandleFunc("GET /api/registrations/{id}/deck-photo", s.requireAuth(s.handleDeckPhoto))

	// Catalog (public read; admin add — R7)
	mux.HandleFunc("GET /api/catalog", s.handleListCatalog)
	mux.HandleFunc("POST /api/admin/parts", s.requireAdmin(s.handleCreatePart))

	// R5 admin confirmation queue + actions. D87 — these are the desk's job:
	// staff and admins alike can work the queue, scan a QR, verify, request a
	// retake, record a deck and push a player into the bracket.
	mux.HandleFunc("GET /api/admin/events/{id}/registrations", s.requireStaff(s.handleEventQueue))
	mux.HandleFunc("GET /api/admin/registrations/{id}", s.requireStaff(s.handleAdminRegistration))
	// R5.5 scan: the proof code from the participant's QR resolves to their registration.
	mux.HandleFunc("GET /api/admin/proofs/{code}", s.requireStaff(s.handleRegistrationByProof))
	mux.HandleFunc("POST /api/admin/registrations/{id}/confirm", s.requireStaff(s.handleConfirm))
	mux.HandleFunc("POST /api/admin/registrations/{id}/retake", s.requireStaff(s.handleRetake))
	mux.HandleFunc("POST /api/admin/registrations/{id}/beys", s.requireStaff(s.handleAdminBey))
	mux.HandleFunc("POST /api/admin/registrations/{id}/deck-photo", s.requireStaff(s.handleAdminDeckPhoto))

	// R6 Challonge add & auto-create
	mux.HandleFunc("POST /api/admin/registrations/{id}/add-to-bracket", s.requireStaff(s.handleAddToBracket))
	// R6 event-card action: create the bracket if missing + add all confirmed.
	mux.HandleFunc("POST /api/admin/events/{id}/sync-to-bracket", s.requireAdmin(s.handleSyncToBracket))
	// R6.6 view-all-matches: every match on the event's bracket (both stages).
	mux.HandleFunc("GET /api/events/{id}/matches", s.requireAuth(s.handleEventMatches))

	// R10 fold the bracket's finished matches into season RP (admin-triggered,
	// idempotent). Distinct from the push-direction sync-to-bracket above.
	mux.HandleFunc("POST /api/admin/events/{id}/sync-ratings", s.requireAdmin(s.handleSyncRatings))

	// R9 leaderboard (public homepage — no token; D20)
	mux.HandleFunc("GET /api/leaderboard", s.handleLeaderboard)

	// R11 player profile, match history and avatar. All three are login-only
	// (D40/D54/D75): the board shows a player's initials until a signed-in
	// visitor asks for the image.
	mux.HandleFunc("GET /api/users/{id}/profile", s.requireAuth(s.handleProfile))
	mux.HandleFunc("GET /api/users/{id}/matches", s.requireAuth(s.handlePlayerMatches))
	mux.HandleFunc("PUT /api/me/avatar", s.requireAuth(s.handleUploadAvatar))
	mux.HandleFunc("GET /api/users/{id}/avatar", s.requireAuth(s.handleAvatar))

	return withSecurityHeaders(logRequests(mux))
}

// --- R1 handlers ---

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Username string `json:"username"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	user, token, err := s.authSvc.Register(r.Context(), auth.RegisterInput{
		Email: in.Email, Password: in.Password, Username: in.Username,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"user":  userView(user),
		"token": token,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	user, token, err := s.authSvc.LoginWithPassword(r.Context(), in.Email, in.Password)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":  userView(user),
		"token": token,
	})
}

func (s *Server) handleGoogleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	user, token, err := s.authSvc.LoginWithGoogle(r.Context(), in.Code)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":  userView(user),
		"token": token,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	c := currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"id":       c.Subject,
		"email":    c.Email,
		"username": c.Username,
		"role":     c.Role,
	})
}

// --- R2 handlers ---

func (s *Server) handleCreateSeason(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string    `json:"name"`
		StartsAt time.Time `json:"starts_at"`
		EndsAt   time.Time `json:"ends_at"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sn, err := s.eventsSvc.CreateSeason(r.Context(), events.SeasonInput{
		Name: in.Name, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, seasonView(sn))
}

func (s *Server) handleListSeasons(w http.ResponseWriter, r *http.Request) {
	seasons, err := s.eventsSvc.ListSeasons(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(seasons))
	for _, sn := range seasons {
		out = append(out, seasonView(sn))
	}
	writeJSON(w, http.StatusOK, map[string]any{"seasons": out})
}

func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SeasonID     string    `json:"season_id"`
		Name         string    `json:"name"`
		Date         time.Time `json:"date"`
		Location     string    `json:"location"`
		Notes        string    `json:"notes"`
		PriceIDR     int64     `json:"price_idr"`
		DeckSize     int       `json:"deck_size"`
		Status       string    `json:"status"`
		IsRated      *bool     `json:"is_rated"` // omitted → rated (D36)
		ChallongeURL *string   `json:"challonge_url"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ev, err := s.eventsSvc.CreateEvent(r.Context(), events.EventInput{
		SeasonID: in.SeasonID, Name: in.Name, Date: in.Date, Location: in.Location,
		Notes: in.Notes, PriceIDR: in.PriceIDR, DeckSize: in.DeckSize,
		Status:  domain.EventStatus(in.Status),
		IsRated: in.IsRated, ChallongeURL: in.ChallongeURL,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, eventView(ev))
}

func (s *Server) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SeasonID     string    `json:"season_id"` // R2.8 — move the event's leaderboard
		Name         string    `json:"name"`
		Date         time.Time `json:"date"`
		Location     string    `json:"location"`
		Notes        string    `json:"notes"`
		PriceIDR     *int64    `json:"price_idr"` // present → store it, including 0 (free)
		DeckSize     int       `json:"deck_size"`
		Status       string    `json:"status"`
		IsRated      *bool     `json:"is_rated"`
		ChallongeURL *string   `json:"challonge_url"` // "" clears the link
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var price int64
	if in.PriceIDR != nil {
		price = *in.PriceIDR
	}
	ev, err := s.eventsSvc.UpdateEvent(r.Context(), r.PathValue("id"), events.EventInput{
		SeasonID: in.SeasonID,
		Name:     in.Name, Date: in.Date, Location: in.Location, Notes: in.Notes,
		PriceIDR: price, PriceIDRSet: in.PriceIDR != nil, DeckSize: in.DeckSize,
		Status:  domain.EventStatus(in.Status),
		IsRated: in.IsRated, ChallongeURL: in.ChallongeURL,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, eventView(ev))
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	// D81 — the list is every open/closed event across all seasons. The
	// optional ?season_id= still narrows it for callers that ask.
	eventsList, err := s.eventsSvc.ListPublicEvents(r.Context(), r.URL.Query().Get("season_id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(eventsList))
	for _, ev := range eventsList {
		out = append(out, eventView(ev))
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

// handleResolveJoinCode is the one public door into a single event (R2.4/D63):
// whoever holds the link gets the event card, and an unknown code is a plain
// 404 — the view is the same one the event list serves, so the join page can
// render an event it has never seen before.
func (s *Server) handleResolveJoinCode(w http.ResponseWriter, r *http.Request) {
	ev, err := s.eventsSvc.ResolveJoinCode(r.Context(), r.PathValue("code"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": eventView(ev)})
}

// --- R3 handlers ---

func (s *Server) handleListAllEvents(w http.ResponseWriter, r *http.Request) {
	all, err := s.eventsSvc.ListAllEvents(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(all))
	for _, ev := range all {
		// D93 — completed events are history, not desk work. The admin still
		// receives them so the console can reveal them behind a button; staff
		// never see them in this list.
		if ev.Status == domain.EventStatusCompleted && !isAdminRequest(r) {
			continue
		}
		counts, err := s.checkSvc.EventRegistrationCounts(r.Context(), ev.ID)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		out = append(out, eventViewWithCounts(ev, counts))
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

func (s *Server) handleRegisterForEvent(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r).Subject
	var in struct {
		UserID string `json:"user_id"`
	}
	// The body is optional: the original owner-only call posts none. A manager
	// names the active member in user_id (R15.6).
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	target := strings.TrimSpace(in.UserID)
	if target == "" {
		target = actor
	}
	reg, err := s.regSvc.RegisterAs(r.Context(), actor, target, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	v, err := s.regSvc.ViewFor(r.Context(), actor, reg.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	msg := "registered — declare your deck's bey parts + one deck photo for admin confirmation"
	if target != actor {
		msg = "member registered — they can declare their own deck from their account"
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"registration": registrationView(v),
		"message":      msg,
	})
}

func (s *Server) handleMyRegistrations(w http.ResponseWriter, r *http.Request) {
	views, err := s.regSvc.ListOwn(r.Context(), currentUser(r).Subject)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(views))
	for _, v := range views {
		out = append(out, registrationView(v))
	}
	writeJSON(w, http.StatusOK, map[string]any{"registrations": out})
}

func (s *Server) handleMyRegistration(w http.ResponseWriter, r *http.Request) {
	// Owners and an active family manager can open the same card (R15.6); an
	// unrelated caller still gets 404.
	v, err := s.regSvc.ViewFor(r.Context(), currentUser(r).Subject, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registration": registrationView(v)})
}

// handleMarkArrivingLate is the participant's own "I'm running late" switch
// (D99). The service enforces both halves — ownership and the event-day window
// — so a client cannot open it early by hiding the button.
func (s *Server) handleMarkArrivingLate(w http.ResponseWriter, r *http.Request) {
	v, err := s.regSvc.MarkArrivingLateAs(r.Context(), currentUser(r).Subject, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": registrationView(v),
		"message": "You're marked arriving late. Contact the admin/desk now so a person can verify it — " +
			"the mark is not automatic. The desk sees it in the check-in queue.",
	})
}

// handleMarkAtDesk is the participant's "I'm at the desk" arrival signal (D107).
// The service owns the ±hour window and the ownership check, so hiding the
// button is never what enforces the rule.
func (s *Server) handleMarkAtDesk(w http.ResponseWriter, r *http.Request) {
	v, err := s.regSvc.MarkAtDeskAs(r.Context(), currentUser(r).Subject, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": registrationView(v),
		"message": "You're marked at the desk. A person still verifies you and collects the entry fee at the table — " +
			"the mark is not automatic. The desk sees you in the At desk filter.",
	})
}

// --- views ---

func seasonView(s domain.Season) map[string]any {
	return map[string]any{
		"id": s.ID, "name": s.Name,
		"starts_at": s.StartsAt, "ends_at": s.EndsAt,
	}
}

// eventViewWithCounts is the admin/desk event row (D94): the ordinary event
// card plus the live registration counts. Public event reads never call this,
// so sign-up numbers stay on the desk's side of the app.
func eventViewWithCounts(e domain.Event, c checkin.RegistrationCounts) map[string]any {
	m := eventView(e)
	m["registration_counts"] = map[string]any{
		"registered": c.Registered,
		"accepted":   c.Accepted,
		"in_bracket": c.InBracket,
		"late":       c.Late,
	}
	return m
}

func eventView(e domain.Event) map[string]any {
	return map[string]any{
		"id":          e.ID,
		"season_id":   e.SeasonID,
		"season_name": e.SeasonName,
		"name":        e.Name,
		"date":        e.Date,
		"location":    e.Location,
		"notes":       e.Notes,
		"price_idr":   e.PriceIDR,
		"deck_size":   e.DeckSize,
		"status":      e.Status,
		"is_rated":    e.IsRated,
		// R2.4 — the share code behind the event's join link and QR. It is the
		// public handle for the event, so it travels with the event everywhere.
		"join_code":     e.JoinCode,
		"challonge_url": e.ChallongeURL,
	}
}

func registrationView(v registration.View) map[string]any {
	m := map[string]any{
		"id":         v.Registration.ID,
		"event":      eventView(v.Event),
		"status":     v.Registration.Status,
		"created_at": v.Registration.CreatedAt,
		// D99 — the player's card shows whether they are flagged late and
		// whether the server would accept the late press right now.
		"checkin_mark":     string(v.Registration.CheckinMark),
		"can_mark_late":    v.CanMarkLate,
		"at_desk":          v.Registration.AtDesk(),
		"can_mark_at_desk": v.CanMarkAtDesk,
		// D102 — only a Verified-at-the-table press settles the fee; a late
		// player is in the bracket but still pays when they arrive.
		"paid": v.Registration.PaymentSettled(),
	}
	if v.Registration.AtDeskAt != nil {
		m["at_desk_at"] = v.Registration.AtDeskAt
	}
	if v.Registration.ConfirmedAt != nil {
		m["confirmed_at"] = v.Registration.ConfirmedAt
	}
	m["owner_id"] = v.OwnerID
	m["owner_username"] = v.Username
	// The server still authorizes the cancel; this flag only decides whether the
	// card offers the action.
	m["can_cancel"] = v.Registration.Status == domain.RegStatusRegistered || v.Registration.Status == domain.RegStatusSubmitted
	if v.ShowProof {
		m["proof_code"] = v.Registration.ProofCode
		// The desk QR is labelled with the name it stands for (D62): the code
		// alone cannot tell the admin whose registration they are scanning.
		m["username"] = v.Username
	}
	return m
}

// --- middleware ---

// requireAuth verifies the Bearer token before allowing the handler (AC-R1.3).
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			writeErrorCode(w, http.StatusUnauthorized, "missing bearer token", "token_missing")
			return
		}
		claims, err := s.authSvc.VerifyToken(token)
		if err != nil {
			writeErrorCode(w, http.StatusUnauthorized, "invalid or expired token", "token_invalid")
			return
		}
		next(w, r.WithContext(withClaims(r.Context(), claims)))
	}
}

// requireAdmin restricts a handler to admins (AC-R2.2).
// requireStaff restricts a handler to the desk: staff and admins. It is the
// registration-side half of the admin surface (D87) — queue, scan, verify,
// deck and bracket entry — not season/event/user administration.
func (s *Server) requireStaff(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		role := domain.Role(currentUser(r).Role)
		if role != domain.RoleAdmin && role != domain.RoleStaff {
			writeErrorCode(w, http.StatusForbidden, "staff role required", "staff_only")
			return
		}
		next(w, r)
	})
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if domain.Role(currentUser(r).Role) != domain.RoleAdmin {
			writeErrorCode(w, http.StatusForbidden, "admin role required", "admin_only")
			return
		}
		next(w, r)
	})
}

type ctxKey int

const claimsKey ctxKey = 0

func withClaims(ctx context.Context, c auth.Claims) context.Context {
	return context.WithValue(ctx, claimsKey, c)
}

func currentUser(r *http.Request) auth.Claims {
	c, _ := r.Context().Value(claimsKey).(auth.Claims)
	return c
}

// isAdminRequest reports whether the verified session carries the superadmin
// role. It is for shaping a response (D91 — email is admin-only), never for
// access control; the route middleware does that.
func isAdminRequest(r *http.Request) bool {
	return domain.Role(currentUser(r).Role) == domain.RoleAdmin
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

// --- helpers ---

// seasonID resolves ?season_id=, falling back to the current season — the same
// resolution the public board and the event list use, so every read of a season
// agrees on which one it means.
// seasonID resolves the season a read defaults to: an explicit ?season_id=
// wins, otherwise the admin's pinned default when set, otherwise the
// date-based current season (D77).
func (s *Server) seasonID(r *http.Request) (string, error) {
	if id := r.URL.Query().Get("season_id"); id != "" {
		return id, nil
	}
	cur, err := s.eventsSvc.DefaultSeason(r.Context())
	if err != nil {
		return "", err
	}
	return cur.ID, nil
}

func userView(u domain.User) map[string]any {
	return map[string]any{
		"id":       u.ID,
		"email":    u.Email,
		"username": u.Username,
		"role":     u.Role,
	}
}

func readJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeErrorCode is writeError with a stable machine-readable `code` beside the
// human message (R1.10). The code is what a form reacts to — "wrong password"
// and "this account is disabled" need different sentences — so it must not
// change casually, and it must never be the thing that reveals whether an
// email is registered: that is why an unknown email and a wrong password share
// `wrong_credentials`.
func writeErrorCode(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	// R1.11 — every refusal a screen shows carries a code, so the screen can
	// write it in the reader's language instead of printing this English prose.
	case errors.Is(err, domain.ErrEmailTaken):
		writeErrorCode(w, http.StatusConflict, err.Error(), "email_taken")
	case errors.Is(err, domain.ErrUsernameTaken):
		writeErrorCode(w, http.StatusConflict, err.Error(), "username_taken")
	case errors.Is(err, domain.ErrSeasonNameTaken):
		writeErrorCode(w, http.StatusConflict, err.Error(), "season_name_taken")
	case errors.Is(err, domain.ErrPartNameTaken):
		writeErrorCode(w, http.StatusConflict, err.Error(), "part_name_taken")
	case errors.Is(err, domain.ErrAlreadyRegistered):
		writeErrorCode(w, http.StatusConflict, err.Error(), "already_registered")
	case errors.Is(err, domain.ErrInvalidInput):
		writeErrorCode(w, http.StatusUnprocessableEntity, "invalid input", "invalid_input")
	// Registration named the field, so the player can fix it (R1.1).
	case errors.Is(err, domain.ErrInvalidEmail):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "invalid_email")
	case errors.Is(err, domain.ErrInvalidUsername):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "invalid_username")
	case errors.Is(err, domain.ErrWeakPassword):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "weak_password")
	case errors.Is(err, domain.ErrEventNotOpen):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "event_not_open")
	case errors.Is(err, domain.ErrPartUnavailable):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "part_unavailable")
	case errors.Is(err, domain.ErrInvalidImage):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "invalid_image")
	case errors.Is(err, domain.ErrBeyNotEditable):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "bey_not_editable")
	case errors.Is(err, domain.ErrDeckFull):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "deck_full")
	// Bey composition (D49) — each error names the rule that was broken, so the
	// deck editor keeps the server's sentence rather than a generic one.
	case errors.Is(err, domain.ErrBeyComposition):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "bey_composition")
	case errors.Is(err, domain.ErrOverBladeNeedsExpand):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "over_blade_needs_expand")
	case errors.Is(err, domain.ErrRatchetRestricted):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "ratchet_restricted")
	case errors.Is(err, domain.ErrPartRepeated):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "part_repeated")
	// R1.10 — the sign-in door says which kind of refusal this was, so the form
	// can answer in the reader's language. An unknown email and a wrong password
	// deliberately share one message and one code (no account-existence oracle,
	// D84's spirit); the shelved Google door is its own kind, not a bad password.
	case errors.Is(err, domain.ErrWrongPassword):
		writeErrorCode(w, http.StatusUnauthorized, "authentication failed", "wrong_credentials")
	case errors.Is(err, domain.ErrGoogleMismatch):
		writeErrorCode(w, http.StatusUnauthorized, "google sign-in is not available", "google_unavailable")
	case errors.Is(err, domain.ErrAlreadyInBracket):
		writeErrorCode(w, http.StatusConflict, err.Error(), "already_in_bracket")
	case errors.Is(err, domain.ErrBracketUnfinished):
		writeErrorCode(w, http.StatusConflict, err.Error(), "bracket_unfinished")
	case errors.Is(err, domain.ErrNoBracket):
		writeErrorCode(w, http.StatusConflict, err.Error(), "no_bracket")
	case errors.Is(err, domain.ErrEventHasResults):
		writeErrorCode(w, http.StatusConflict, err.Error(), "event_has_results")
	case errors.Is(err, domain.ErrLateMarkClosed):
		writeErrorCode(w, http.StatusConflict, err.Error(), "late_mark_closed")
	case errors.Is(err, domain.ErrAtDeskClosed):
		writeErrorCode(w, http.StatusConflict, err.Error(), "at_desk_closed")
	case errors.Is(err, domain.ErrAlreadyInFamily):
		writeErrorCode(w, http.StatusConflict, err.Error(), "already_in_family")
	case errors.Is(err, domain.ErrAlreadyFamilyManager):
		writeErrorCode(w, http.StatusConflict, err.Error(), "already_family_manager")
	case errors.Is(err, domain.ErrFamilyNotDraft):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_not_draft")
	case errors.Is(err, domain.ErrFamilyNotActive):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_not_active")
	case errors.Is(err, domain.ErrFamilyPending):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_pending")
	case errors.Is(err, domain.ErrFamilyLeader):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_leader")
	case errors.Is(err, domain.ErrFamilyMemberInactive):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_member_inactive")
	case errors.Is(err, domain.ErrNotCancellable):
		writeErrorCode(w, http.StatusConflict, err.Error(), "not_cancellable")
	case errors.Is(err, domain.ErrFamilyReviewLocked):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_review_locked")
	case errors.Is(err, domain.ErrFamilyLeaderRemove):
		writeErrorCode(w, http.StatusConflict, err.Error(), "family_leader_remove")
	case errors.Is(err, domain.ErrLastAdmin):
		writeErrorCode(w, http.StatusConflict, err.Error(), "last_admin")
	case errors.Is(err, domain.ErrFamilyNeedsMember):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "family_needs_member")
	case errors.Is(err, domain.ErrFamilyUpdateEmpty):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "family_update_empty")
	case errors.Is(err, domain.ErrNotConfirmed):
		writeErrorCode(w, http.StatusUnprocessableEntity, err.Error(), "not_confirmed")
	case errors.Is(err, domain.ErrRegistrationChanged):
		// R5.12 — the desk's write lost a race and the fresh row cannot take the
		// action; the message says so instead of pretending the press worked.
		writeErrorCode(w, http.StatusConflict, err.Error(), "registration_changed")
	case errors.Is(err, domain.ErrInviteExpired):
		writeErrorCode(w, http.StatusGone, err.Error(), "invite_expired")
	case errors.Is(err, domain.ErrInviteUsed):
		writeErrorCode(w, http.StatusGone, err.Error(), "invite_used")
	case errors.Is(err, domain.ErrInviteRevoked):
		writeErrorCode(w, http.StatusGone, err.Error(), "invite_revoked")
	case errors.Is(err, domain.ErrInviteUnavailable):
		writeErrorCode(w, http.StatusGone, err.Error(), "invite_unavailable")
	case errors.Is(err, domain.ErrFamilyManagerOnly):
		writeErrorCode(w, http.StatusForbidden, err.Error(), "family_manager_only")
	case errors.Is(err, domain.ErrAccountDisabled):
		// R1.8 — losing access is 403, not 401: the credentials were fine, the
		// account is switched off. Recovering means an admin re-enabling it.
		// R1.10 — the form names that recovery instead of saying "wrong password".
		writeErrorCode(w, http.StatusForbidden, err.Error(), "account_disabled")
	case errors.Is(err, domain.ErrChallonge):
		// Challonge is a downstream system — tell the admin what happened and
		// leave the registration retryable (AC-R6.3). The detail is the third
		// party's own words, so this one stays uncoded and untranslated.
		writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeErrorCode(w, http.StatusNotFound, err.Error(), "not_found")
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// withSecurityHeaders adds the response headers the browser needs to treat the
// API's answers as data, never as a document. There is deliberately no CORS
// allow-list: the browser reaches this API same-origin through the Next proxy,
// so a cross-origin caller has no legitimate reason to read it — and a wildcard
// ACAO would let any website read authenticated responses it could trick a
// visitor into requesting. Server-to-server calls are unaffected by CORS.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Uploaded deck photos and avatars are served from this API; nosniff
		// stops a browser from reinterpreting their bytes as HTML or script.
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}
