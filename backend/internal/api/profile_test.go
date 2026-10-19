package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

// seedCard adds one player's season row to the store's ratings, so the board
// and the profile have something to show. The HTTP tests are about what the
// endpoints answer, not about the engine's arithmetic — a real season's rows
// are written by the rebuild (R9.5).
func seedCard(t *testing.T, st *store.MemoryStore, seasonID, userID string, rp float64, games, wins, losses, draws int) {
	t.Helper()
	ctx := context.Background()
	rows, err := st.ListSeasonRatings(ctx, seasonID)
	if err != nil {
		t.Fatalf("seed card: %v", err)
	}
	rows = append(rows, domain.PlayerRating{
		SeasonID: seasonID, UserID: userID, Rating: rp, Games: games,
		Wins: wins, Losses: losses, Draws: draws, UpdatedAt: time.Now(),
	})
	if err := st.ReplaceSeasonRatings(ctx, seasonID, rows); err != nil {
		t.Fatalf("seed card: %v", err)
	}
}

// seedPlayedMatch records a rated match the way a results sync would, including
// the ±RP each side moved (R11.2).
func seedPlayedMatch(t *testing.T, st *store.MemoryStore, seasonID, eventID string, a, b domain.MatchSide, scoreA float64, aDelta, bDelta *int) {
	t.Helper()
	seedPlayedMatchAt(t, st, seasonID, eventID, a, b, scoreA, aDelta, bDelta, 0)
}

// seedPlayedMatchAt also sets the bracket's play order, which is what the
// history sorts by inside a stage (D57).
func seedPlayedMatchAt(t *testing.T, st *store.MemoryStore, seasonID, eventID string, a, b domain.MatchSide, scoreA float64, aDelta, bDelta *int, playOrder int64) {
	t.Helper()
	seedPlayedMatchStage(t, st, seasonID, eventID, a, b, scoreA, aDelta, bDelta, "", playOrder)
}

// seedPlayedMatchStage sets both ordering keys: the stage outranks the play
// order, because Challonge restarts play order at each stage (D57).
func seedPlayedMatchStage(t *testing.T, st *store.MemoryStore, seasonID, eventID string, a, b domain.MatchSide, scoreA float64, aDelta, bDelta *int, stage string, playOrder int64) {
	t.Helper()
	seedPlayedMatchPlayedAt(t, st, seasonID, eventID, a, b, scoreA, aDelta, bDelta, stage, playOrder, time.Time{}, 0, 0)
}

// seedPlayedMatchPlayedAt also carries when the bracket recorded the result —
// the ordering key inside a stage and the timestamp the page prints (R11.2) —
// and the round totals each side finished on (R8.7).
func seedPlayedMatchPlayedAt(t *testing.T, st *store.MemoryStore, seasonID, eventID string, a, b domain.MatchSide, scoreA float64, aDelta, bDelta *int, stage string, playOrder int64, playedAt time.Time, aPoints, bPoints int) {
	t.Helper()
	if err := st.RecordMatch(context.Background(), domain.MatchResult{
		ID: id.New(), SeasonID: seasonID, EventID: eventID, Source: "challonge",
		ExternalID: id.New(), A: a, B: b, ScoreA: scoreA, Stage: stage, PlayOrder: playOrder,
		ARPDelta: aDelta, BRPDelta: bDelta, PlayedAt: playedAt,
		APoints: aPoints, BPoints: bPoints, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed match: %v", err)
	}
}

func card(t *testing.T, h http.Handler, playerToken, userID string) map[string]any {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodGet, "/api/users/"+userID+"/profile", "", playerToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("profile %s: got %d; body=%v", userID, rec.Code, body)
	}
	p, ok := body["profile"].(map[string]any)
	if !ok {
		t.Fatalf("no profile in %v", body)
	}
	return p
}

// AC-R11.3/AC-R11.4/D75 — a profile, a history and an avatar are all
// login-only. A player with no avatar is a plain 404 once signed in, and an
// upload always belongs to the signed-in player.
func TestProfileRoutesAuthBoundary(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	createSeason(t, h, admin)
	player := registerToken(t, h, "player@example.com", "player_one")
	u, err := st.GetUserByUsername(context.Background(), "player_one")
	if err != nil {
		t.Fatalf("user: %v", err)
	}

	for _, path := range []string{"/api/users/" + u.ID + "/profile", "/api/users/" + u.ID + "/matches"} {
		if rec, _ := doJSON(t, h, http.MethodGet, path, "", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s: got %d, want 401", path, rec.Code)
		}
		if rec, _ := doJSON(t, h, http.MethodGet, path, "", player); rec.Code != http.StatusOK {
			t.Errorf("signed-in %s: got %d, want 200", path, rec.Code)
		}
	}

	// The image is login-only (D75): anonymous gets 401, and a signed-in
	// caller with nothing uploaded gets a plain 404.
	if rec := getBytes(t, h, "/api/users/"+u.ID+"/avatar", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous avatar: got %d, want 401", rec.Code)
	}
	if rec := getBytes(t, h, "/api/users/"+u.ID+"/avatar", player); rec.Code != http.StatusNotFound {
		t.Errorf("signed-in avatar with none uploaded: got %d, want 404", rec.Code)
	}
	if rec, _ := doPhotoUpload(t, h, http.MethodPut, "/api/me/avatar", "", pngBytes()); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous avatar upload: got %d, want 401", rec.Code)
	}
	// An id that is nobody is a 404 here like anywhere else.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/users/nobody/profile", "", player); rec.Code != http.StatusNotFound {
		t.Errorf("unknown player: got %d, want 404", rec.Code)
	}
}

// AC-R11.1/D72 — a ranked player's card carries RP, record, win % and rank; a
// provisional player's card carries the RP and the games left before ranking,
// but no rank or band; a player under five games carries no RP at all. All out
// of the same endpoint, for anyone signed in.
func TestProfileViewCalibratedProvisionalAndHidden(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)
	viewer := registerToken(t, h, "viewer@example.com", "viewer")

	registerToken(t, h, "top@example.com", "top_player")
	top, err := st.GetUserByUsername(context.Background(), "top_player")
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	seedCard(t, st, seasonID, top.ID, 1380, 18, 14, 4, 0)

	registerToken(t, h, "provisional@example.com", "provisional_player")
	provisional, err := st.GetUserByUsername(context.Background(), "provisional_player")
	if err != nil {
		t.Fatalf("provisional: %v", err)
	}
	seedCard(t, st, seasonID, provisional.ID, 1420, rating.CalibrationGames-3, 9, 3, 0)

	registerToken(t, h, "rookie@example.com", "rookie")
	rookie, err := st.GetUserByUsername(context.Background(), "rookie")
	if err != nil {
		t.Fatalf("rookie: %v", err)
	}
	seedCard(t, st, seasonID, rookie.ID, 1310, rating.RatingVisibleGames-3, 1, 1, 0)

	p := card(t, h, viewer, top.ID)
	if p["username"] != "top_player" || p["calibrated"] != true || p["provisional"] != false {
		t.Errorf("card = %v, want a calibrated top_player", p)
	}
	if p["rating"] != float64(1380) || p["rank"] != float64(1) || p["band"] != "Top 20%" {
		t.Errorf("numbers = %v/%v/%v, want 1380 / rank 1 / Top 20%%", p["rating"], p["rank"], p["band"])
	}
	if p["games"] != float64(18) || p["wins"] != float64(14) || p["losses"] != float64(4) || p["win_percent"] != float64(78) {
		t.Errorf("record = %v, want 14-4 of 18 (78%%)", p)
	}
	if p["games_needed"] != float64(0) || p["games_to_rating"] != float64(0) {
		t.Errorf("games_needed/to_rating = %v/%v, want 0/0 once calibrated", p["games_needed"], p["games_to_rating"])
	}
	if season, _ := p["season"].(map[string]any); season == nil || season["id"] != seasonID {
		t.Errorf("season = %v, want the current one", p["season"])
	}

	// A provisional player holds more RP than the rank-1 player, but the card
	// tags it and withholds rank and band (D72).
	r := card(t, h, viewer, provisional.ID)
	if r["calibrated"] != false || r["provisional"] != true || r["rating_visible"] != true {
		t.Errorf("provisional flags = %v/%v/%v, want false/true/true",
			r["calibrated"], r["provisional"], r["rating_visible"])
	}
	if r["rating"] != float64(1420) || r["rank"] != nil || r["band"] != "" {
		t.Errorf("provisional numbers = %v/%v/%v, want 1420 with no rank or band",
			r["rating"], r["rank"], r["band"])
	}
	if r["games_needed"] != float64(3) || r["games_to_rating"] != float64(0) ||
		r["games"] != float64(rating.CalibrationGames-3) {
		t.Errorf("provisional games = %v, %v to rank, %v to rating; want %d, 3, 0",
			r["games"], r["games_needed"], r["games_to_rating"], rating.CalibrationGames-3)
	}

	// Under five games the season row holds an RP, but the card must not leak it.
	hidden := card(t, h, viewer, rookie.ID)
	if hidden["calibrated"] != false || hidden["provisional"] != false || hidden["rating_visible"] != false {
		t.Errorf("rookie flags = %v/%v/%v, want false/false/false",
			hidden["calibrated"], hidden["provisional"], hidden["rating_visible"])
	}
	if hidden["rating"] != nil || hidden["rank"] != nil || hidden["band"] != "" {
		t.Errorf("rookie numbers = %v/%v/%v, want no RP, rank or band", hidden["rating"], hidden["rank"], hidden["band"])
	}
	if hidden["games_to_rating"] != float64(3) ||
		hidden["games_needed"] != float64(rating.CalibrationGames-(rating.RatingVisibleGames-3)) ||
		hidden["games"] != float64(rating.RatingVisibleGames-3) {
		t.Errorf("rookie games = %v with %v to rating and %v to rank, want %d with 3 and %d",
			hidden["games"], hidden["games_to_rating"], hidden["games_needed"],
			rating.RatingVisibleGames-3, rating.CalibrationGames-(rating.RatingVisibleGames-3))
	}
}

// AC-R11.2 — the history is newest first, each row naming the opponent (a
// guest's bracket name counts), the event and the date, with the ±RP that match
// moved them.
func TestPlayerMatchesHistory(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)
	me := registerToken(t, h, "me@example.com", "me_player")
	registerToken(t, h, "rival@example.com", "rival_player")

	rec, body := doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "completed", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: got %d; body=%v", rec.Code, body)
	}
	evID, _ := body["id"].(string)

	meU, err := st.GetUserByUsername(context.Background(), "me_player")
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	rivalU, err := st.GetUserByUsername(context.Background(), "rival_player")
	if err != nil {
		t.Fatalf("rival: %v", err)
	}
	mine := domain.MatchSide{UserID: meU.ID, Name: "me_player"}
	rival := domain.MatchSide{UserID: rivalU.ID, Name: "rival_player"}
	guest := domain.MatchSide{Name: "guest-entry"}
	win, loss := 18, -22

	// The bracket's order, deliberately not the insertion order: the top-cut
	// final (play 2) is written first, the group stage after it. Its play order
	// is LOWER than the group's last round, because Challonge restarts at each
	// stage — the stage still puts it first. A match I am not in must not
	// appear at all.
	finalAt := time.Date(2026, 10, 17, 7, 20, 47, 0, time.UTC)
	seedPlayedMatchPlayedAt(t, st, seasonID, evID, mine, rival, rating.ScoreWin, &win, &loss, domain.StageBracket, 2, finalAt, 4, 3)
	seedPlayedMatchStage(t, st, seasonID, evID, mine, rival, rating.ScoreWin, &win, &loss, domain.StageGroup, 27)
	seedPlayedMatchStage(t, st, seasonID, evID, guest, mine, rating.ScoreWin, nil, &loss, domain.StageGroup, 5)
	seedPlayedMatchStage(t, st, seasonID, evID, rival, guest, rating.ScoreWin, &win, nil, domain.StageGroup, 30)
	// A match recorded before a match carried its ±RP.
	if err := st.RecordMatch(context.Background(), domain.MatchResult{
		ID: id.New(), SeasonID: seasonID, EventID: evID, Source: "legacy", ExternalID: id.New(),
		A: mine, B: domain.MatchSide{Name: "old-timer"}, ScoreA: rating.ScoreWin,
		CreatedAt: time.Now().Add(-30 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("seed legacy match: %v", err)
	}

	rec, body = doJSON(t, h, http.MethodGet, "/api/users/"+meU.ID+"/matches", "", me)
	if rec.Code != http.StatusOK {
		t.Fatalf("history: got %d; body=%v", rec.Code, body)
	}
	rows, _ := body["matches"].([]any)
	if len(rows) != 4 {
		t.Fatalf("history = %d rows, want 4 (the rival-vs-guest match is not mine)", len(rows))
	}
	first, _ := rows[0].(map[string]any)
	if first["result"] != "win" || first["opponent"] != "rival_player" || first["opponent_user_id"] != rivalU.ID {
		t.Errorf("newest row = %v, want the win over the rival", first)
	}
	if first["rp_delta"] != float64(win) || first["event_name"] == "" || first["event_id"] != evID {
		t.Errorf("newest row = %v, want ±RP %d on the event that was played", first, win)
	}
	if first["stage"] != domain.StageBracket {
		t.Errorf("newest row stage = %v, want the top cut even though its play order is lower", first["stage"])
	}
	if first["date"] == nil || first["date"] == "" {
		t.Errorf("newest row has no date: %v", first)
	}
	if first["played_at"] != finalAt.Format(time.RFC3339) {
		t.Errorf("newest row played_at = %v, want %v", first["played_at"], finalAt.Format(time.RFC3339))
	}
	if first["points_for"] != float64(4) || first["points_against"] != float64(3) {
		t.Errorf("newest row score = %v–%v, want 4–3", first["points_for"], first["points_against"])
	}
	groupRow, _ := rows[1].(map[string]any)
	if groupRow["stage"] != domain.StageGroup || groupRow["opponent"] != "rival_player" {
		t.Errorf("second row = %v, want the group stage's last round", groupRow)
	}
	guestRow, _ := rows[2].(map[string]any)
	if guestRow["result"] != "loss" || guestRow["opponent"] != "guest-entry" || guestRow["opponent_user_id"] != "" {
		t.Errorf("second row = %v, want the loss to the guest's bracket name", guestRow)
	}
	if guestRow["rp_delta"] != float64(loss) {
		t.Errorf("the loss to the guest stored ±RP %v, want %d", guestRow["rp_delta"], loss)
	}
	// The oldest row predates stored ±RP: the client draws a dash, never a zero.
	oldest, _ := rows[3].(map[string]any)
	if oldest["opponent"] != "old-timer" || oldest["rp_delta"] != nil {
		t.Errorf("oldest row = %v, want a match with no ±RP", oldest)
	}
	// Newest first, all the way down.
	for i := 1; i < len(rows); i++ {
		prev, _ := rows[i-1].(map[string]any)
		cur, _ := rows[i].(map[string]any)
		prevAt, _ := time.Parse(time.RFC3339Nano, prev["date"].(string))
		curAt, _ := time.Parse(time.RFC3339Nano, cur["date"].(string))
		if prevAt.Before(curAt) {
			t.Errorf("row %d is newer than row %d: history is not newest-first", i-1, i)
		}
	}
}

// AC-R11.3/D75 — an avatar is validated like a deck photo, a rejected upload
// leaves the previous one in place, the image is served to a signed-in caller,
// and the board that draws it points at it.
func TestAvatarUploadReplaceAndServe(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	seasonID := createSeason(t, h, admin)
	player := registerToken(t, h, "player@example.com", "player_one")
	u, err := st.GetUserByUsername(context.Background(), "player_one")
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	seedCard(t, st, seasonID, u.ID, 1300, rating.CalibrationGames, 8, 0, 0)
	path := "/api/users/" + u.ID + "/avatar"

	// A non-image, and an oversized one, are refused and store nothing.
	for _, bad := range [][]byte{[]byte("not an image at all"), make([]byte, 5<<20+1)} {
		rec, _ := doPhotoUpload(t, h, http.MethodPut, "/api/me/avatar", player, bad)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("bad avatar: got %d, want 422", rec.Code)
		}
	}
	if rec := getBytes(t, h, path, player); rec.Code != http.StatusNotFound {
		t.Fatalf("after rejected uploads the avatar is %d, want 404", rec.Code)
	}

	png := pngBytes()
	rec, body := doPhotoUpload(t, h, http.MethodPut, "/api/me/avatar", player, png)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: got %d; body=%v", rec.Code, body)
	}
	if body["avatar_url"] != path {
		t.Errorf("avatar_url = %v, want %s", body["avatar_url"], path)
	}
	// Signed in, and the bytes come back as the type that was sniffed.
	served := getBytes(t, h, path, player)
	if served.Code != http.StatusOK {
		t.Fatalf("serving the avatar: got %d, want 200", served.Code)
	}
	if got := served.Body.Bytes(); len(got) != len(png) {
		t.Errorf("avatar = %d bytes, want %d", len(got), len(png))
	}
	if ct := served.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("content type = %q, want image/png (sniffed, not claimed)", ct)
	}

	// A replacement wins; the board and the card both point at the same image.
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x0, 0x10}
	if rec, _ := doPhotoUpload(t, h, http.MethodPut, "/api/me/avatar", player, jpeg); rec.Code != http.StatusOK {
		t.Fatalf("replace: got %d, want 200", rec.Code)
	}
	// A refused replacement leaves the one already there untouched.
	if rec, _ := doPhotoUpload(t, h, http.MethodPut, "/api/me/avatar", player, []byte("junk")); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad replacement: got %d, want 422", rec.Code)
	}
	served = getBytes(t, h, path, player)
	if ct := served.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("after a refused replacement the avatar is %q, want the previous jpeg", ct)
	}
	p := card(t, h, player, u.ID)
	if p["avatar_url"] != path {
		t.Errorf("card avatar_url = %v, want %s", p["avatar_url"], path)
	}

	// The public board carries the same path, and nothing for a player without
	// an avatar (R9.3).
	rec, body = doJSON(t, h, http.MethodGet, "/api/leaderboard", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: got %d", rec.Code)
	}
	bands, _ := body["bands"].([]any)
	found := false
	for _, b := range bands {
		band, _ := b.(map[string]any)
		players, _ := band["players"].([]any)
		for _, pl := range players {
			row, _ := pl.(map[string]any)
			if row["user_id"] != u.ID {
				continue
			}
			found = true
			if row["avatar_url"] != path {
				t.Errorf("board row avatar_url = %v, want %s", row["avatar_url"], path)
			}
		}
	}
	if !found {
		t.Fatalf("the player is missing from the board: %v", body)
	}
}
