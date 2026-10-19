package standings

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

func newSeason(t *testing.T) (*Service, *store.MemoryStore, string) {
	t.Helper()
	st := store.NewMemoryStore()
	sn, err := st.CreateSeason(context.Background(), domain.Season{
		ID: id.New(), Name: "S1",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("seed season: %v", err)
	}
	return NewService(st), st, sn.ID
}

func seedUser(t *testing.T, st *store.MemoryStore, username string) domain.User {
	t.Helper()
	u := domain.User{
		ID: id.New(), Email: username + "@example.com",
		Username: username, Role: domain.RoleParticipant,
	}
	if err := st.CreateUser(context.Background(), u); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
	return u
}

// rankRow is one seeded rating row. The leaderboard only reads player_ratings,
// so a test that wants a board does not have to play out the matches that would
// produce it — a rebuild is what normally writes these (R9.5).
func rankRow(userID string, rp float64, games int) domain.PlayerRating {
	return domain.PlayerRating{
		UserID: userID, Rating: rp, Games: games, Wins: games, UpdatedAt: time.Now(),
	}
}

// seedRatings writes a whole season's rating rows directly. The store replaces
// the season wholesale, so a test seeds them in one call.
func seedRatings(t *testing.T, st *store.MemoryStore, seasonID string, rows ...domain.PlayerRating) {
	t.Helper()
	for i := range rows {
		rows[i].SeasonID = seasonID
	}
	if err := st.ReplaceSeasonRatings(context.Background(), seasonID, rows); err != nil {
		t.Fatalf("seed ratings: %v", err)
	}
}

// AC-R9.1/AC-R9.2/D72 — calibrated players are ranked in RP order and split
// into the three percentile bands; a provisional player is shown separately,
// unranked, and never counts toward the bands or the pool.
func TestLeaderboardBandsAndHighlights(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	rows := make([]domain.PlayerRating, 0, 13)
	for i := 0; i < 12; i++ {
		u := seedUser(t, st, fmt.Sprintf("p%02d", i))
		rows = append(rows, rankRow(u.ID, float64(1300-i*5), rating.CalibrationGames))
	}
	// A rookie sits on more RP than anyone but has not finished calibration:
	// they must not appear, and must not count toward the percentile pool (D25).
	rookie := seedUser(t, st, "rookie")
	rows = append(rows, rankRow(rookie.ID, 1500, rating.CalibrationGames-1))
	seedRatings(t, st, seasonID, rows...)

	board, err := svc.Leaderboard(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 12 {
		t.Fatalf("players = %d, want 12", board.NumPlayers)
	}
	wantSizes := []int{3, 5, 4} // ceil(20%·12)=3, ceil(60%·12)=8, remainder 4
	wantLabels := []string{BandLabelTop20, BandLabelTop60, BandLabelParticipant}
	if len(board.Bands) != len(wantSizes) {
		t.Fatalf("bands = %d, want %d", len(board.Bands), len(wantSizes))
	}
	for i, band := range board.Bands {
		if band.Label != wantLabels[i] {
			t.Errorf("band %d label = %q, want %q", i, band.Label, wantLabels[i])
		}
		if len(band.Players) != wantSizes[i] {
			t.Errorf("band %d holds %d players, want %d", i, len(band.Players), wantSizes[i])
		}
	}
	if !board.Bands[0].Awarded || !board.Bands[1].Awarded || board.Bands[2].Awarded {
		t.Errorf("awarded = %v/%v/%v, want true/true/false",
			board.Bands[0].Awarded, board.Bands[1].Awarded, board.Bands[2].Awarded)
	}

	first := board.Bands[0].Players[0]
	if first.Rank != 1 || first.Rating != 1300 || first.Username != "p00" || !first.Top10 {
		t.Errorf("rank 1 = %+v, want p00 at 1300, highlighted", first)
	}
	lastBand := board.Bands[2].Players
	last := lastBand[len(lastBand)-1]
	if last.Rank != 12 || last.Top10 {
		t.Errorf("rank 12 = %+v, want unhighlighted", last)
	}
	// D74 — the Everyone view ranks the rookie with everyone else, marked
	// provisional, so they can see their placement. The official view is
	// unchanged, and the percentile pool is still the calibrated twelve.
	if board.Everyone.NumPlayers != 13 {
		t.Fatalf("everyone players = %d, want 13", board.Everyone.NumPlayers)
	}
	preview := board.Everyone.Bands[0].Players[0]
	if preview.Username != "rookie" || preview.Rank != 1 || !preview.Provisional || !preview.RatingVisible {
		t.Errorf("everyone rank 1 = %+v, want the marked rookie", preview)
	}
	if preview.GamesToRating != 0 || preview.GamesNeeded != 1 {
		t.Errorf("rookie countdown = %d/%d, want 0 to RP and 1 to ranked", preview.GamesToRating, preview.GamesNeeded)
	}
	if len(board.Everyone.Calibrating) != 0 {
		t.Errorf("everyone calibrating = %d, want 0 (the rookie is visible)", len(board.Everyone.Calibrating))
	}
	previewP00 := board.Everyone.Bands[0].Players[1]
	if previewP00.Username != "p00" || previewP00.Rank != 2 || previewP00.Provisional {
		t.Errorf("everyone rank 2 = %+v, want p00, not provisional", previewP00)
	}
}

// Equal RP must not shuffle between requests.
func TestLeaderboardTieBreaksByUsername(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	zeta := seedUser(t, st, "zeta")
	alpha := seedUser(t, st, "alpha")
	seedRatings(t, st, seasonID,
		rankRow(zeta.ID, 1250, rating.CalibrationGames),
		rankRow(alpha.ID, 1250, rating.CalibrationGames))

	board, err := svc.Leaderboard(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if got := board.Bands[0].Players[0].Username; got != "alpha" {
		t.Errorf("first on a tie = %q, want alpha", got)
	}
}

// AC-R9.2 — the bands always partition the pool, and every band holds at least
// one player once there are three (no minimum pool, D24).
func TestPercentileCountCoversEveryone(t *testing.T) {
	for n := 0; n <= 40; n++ {
		top20 := percentileCount(bandTop20Percent, n)
		top60 := percentileCount(bandTop60Percent, n)
		sizes := []int{top20, top60 - top20, n - top60}
		if sum := sizes[0] + sizes[1] + sizes[2]; sum != n {
			t.Fatalf("n=%d: band sizes %v sum to %d", n, sizes, sum)
		}
		for i, s := range sizes {
			if s < 0 {
				t.Fatalf("n=%d: band %d is negative (%d)", n, i, s)
			}
		}
		if n >= 1 && sizes[0] < 1 {
			t.Errorf("n=%d: the top band is empty", n)
		}
		if n >= 3 {
			for i, s := range sizes {
				if s < 1 {
					t.Errorf("n=%d: band %d is empty, want at least one player", n, i)
				}
			}
		}
	}
}

// A float 20% rounds 15 up to 4 (15 × 0.2 = 3.0000000000000004); the integer
// boundary must not drift.
func TestPercentileCountNoFloatDrift(t *testing.T) {
	cases := []struct{ pct, n, want int }{
		{20, 15, 3}, {60, 15, 9}, {20, 5, 1}, {60, 5, 3}, {20, 0, 0}, {60, 1, 1},
	}
	for _, c := range cases {
		if got := percentileCount(c.pct, c.n); got != c.want {
			t.Errorf("percentileCount(%d%%, %d) = %d, want %d", c.pct, c.n, got, c.want)
		}
	}
}

// AC-R9.1/R9.2/AC-R9.5 — recording a match changes no rating on its own: the
// season is rated by the rebuild, and one game between two new accounts lands
// on 1212 / 1188 with the ±RP stamped on the match row.
func TestRecordThenRebuildRatesBothPlayers(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	winner := seedUser(t, st, "winner")
	loser := seedUser(t, st, "loser")
	ctx := context.Background()

	match, applied, err := svc.RecordResult(ctx, ApplyInput{
		SeasonID: seasonID, EventID: "ev1", Source: "challonge", ExternalID: "m1",
		A:      domain.MatchSide{UserID: winner.ID, Name: "winner"},
		B:      domain.MatchSide{UserID: loser.ID, Name: "loser"},
		ScoreA: 1, PlayOrder: 7,
	})
	if err != nil || !applied {
		t.Fatalf("record: applied=%v err=%v", applied, err)
	}
	if match.ID == "" || match.ScoreA != 1 || match.PlayOrder != 7 {
		t.Errorf("recorded match = %+v, want the result with its play order", match)
	}
	// The match is on record, but nobody has been rated yet.
	if _, err := st.GetPlayerRating(ctx, seasonID, winner.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("rating after recording only = %v, want ErrNotFound (the rebuild rates)", err)
	}

	report, err := svc.Rebuild(ctx, seasonID)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if report.Players != 2 || report.Matches != 1 || len(report.Moved) != 2 {
		t.Errorf("report = %+v, want 2 players / 1 match / 2 moved", report)
	}

	ra, err := st.GetPlayerRating(ctx, seasonID, winner.ID)
	if err != nil {
		t.Fatalf("winner rating: %v", err)
	}
	rb, err := st.GetPlayerRating(ctx, seasonID, loser.ID)
	if err != nil {
		t.Fatalf("loser rating: %v", err)
	}
	// AC-R8.2 — the season's first game is scored at the same K=24 as any other.
	if ra.Rating != 1212 || rb.Rating != 1188 {
		t.Errorf("ratings = %.0f / %.0f, want 1212 / 1188", ra.Rating, rb.Rating)
	}
	if ra.Games != 1 || ra.Wins != 1 || rb.Games != 1 || rb.Losses != 1 {
		t.Errorf("records = %+v / %+v", ra, rb)
	}

	// R11.2 — the rebuild stamped the ±RP onto the match the profile reads.
	ms, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(ms) != 1 || ms[0].ExternalID != "m1" {
		t.Fatalf("matches = %+v, want the one just recorded", ms)
	}
	if ms[0].ARPDelta == nil || *ms[0].ARPDelta != 12 || ms[0].BRPDelta == nil || *ms[0].BRPDelta != -12 {
		t.Errorf("match ±RP = %v / %v, want +12 / -12", ms[0].ARPDelta, ms[0].BRPDelta)
	}
}

// AC-R8.6/D34 — a guest opponent is scored against the anchor and is never
// tracked; the player still moves, and the guest side carries no ±RP.
func TestRebuildLeavesGuestsUntracked(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	player := seedUser(t, st, "player")
	ctx := context.Background()

	if _, applied, err := svc.RecordResult(ctx, ApplyInput{
		SeasonID: seasonID, EventID: "ev1", Source: "challonge", ExternalID: "m-guest",
		A:      domain.MatchSide{UserID: player.ID, Name: "player"},
		B:      domain.MatchSide{Name: "Walk-in guest"}, // no account
		ScoreA: 0,
	}); err != nil || !applied {
		t.Fatalf("record: applied=%v err=%v", applied, err)
	}
	report, err := svc.Rebuild(ctx, seasonID)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if report.Players != 1 || len(report.Moved) != 1 {
		t.Errorf("report = %+v, want one tracked player", report)
	}
	r, err := st.GetPlayerRating(ctx, seasonID, player.ID)
	if err != nil {
		t.Fatalf("rating: %v", err)
	}
	if r.Rating != 1188 || r.Games != 1 || r.Losses != 1 {
		t.Errorf("vs guest = %+v, want 1188 after one loss", r)
	}
	if _, err := st.GetPlayerRating(ctx, seasonID, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("guest rating err = %v, want ErrNotFound (guests are never tracked)", err)
	}
	ms, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil || len(ms) != 1 {
		t.Fatalf("matches = %+v (err %v)", ms, err)
	}
	if ms[0].ARPDelta == nil || *ms[0].ARPDelta != -12 {
		t.Errorf("player's ±RP = %v, want -12", ms[0].ARPDelta)
	}
	if ms[0].BRPDelta != nil {
		t.Errorf("guest ±RP = %d, want none (D34)", *ms[0].BRPDelta)
	}
}

// D19/AC-R9.2 — re-recording the same (source, external id) must not count the
// game twice, so a re-run of a sync is safe.
func TestRecordResultIsIdempotentPerExternalID(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	ctx := context.Background()
	in := ApplyInput{
		SeasonID: seasonID, Source: "challonge", ExternalID: "m-dupe",
		A: domain.MatchSide{UserID: a.ID}, B: domain.MatchSide{UserID: b.ID}, ScoreA: 1,
	}
	first, applied, err := svc.RecordResult(ctx, in)
	if err != nil || !applied {
		t.Fatalf("first record: applied=%v err=%v", applied, err)
	}
	again, applied, err := svc.RecordResult(ctx, in)
	if err != nil {
		t.Fatalf("second record: %v", err)
	}
	if applied {
		t.Error("re-recording the same match must not change anything")
	}
	if again.ID != first.ID {
		t.Errorf("returned match %q, want the recorded one %q", again.ID, first.ID)
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	r, err := st.GetPlayerRating(ctx, seasonID, a.ID)
	if err != nil {
		t.Fatalf("rating: %v", err)
	}
	if r.Rating != 1212 || r.Games != 1 {
		t.Errorf("after a re-sync = %+v, want a single 1212 game", r)
	}
}

// A match between two guests rates nobody; a non-outcome score is rejected.
func TestRecordResultValidation(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	a := seedUser(t, st, "a")
	ctx := context.Background()
	cases := []struct {
		name string
		in   ApplyInput
		want error
	}{
		{"off-scale score", ApplyInput{SeasonID: seasonID, A: domain.MatchSide{UserID: a.ID}, ScoreA: 0.7}, domain.ErrInvalidInput},
		{"two guests", ApplyInput{SeasonID: seasonID, B: domain.MatchSide{Name: "guest"}, ScoreA: 1}, domain.ErrInvalidInput},
		{"unknown season", ApplyInput{SeasonID: "nope", A: domain.MatchSide{UserID: a.ID}, ScoreA: 1}, domain.ErrNotFound},
	}
	for _, tc := range cases {
		if _, _, err := svc.RecordResult(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

// AC-R8.4/D72 — the leaderboard ranks a player only at the fifteen-game
// calibration gate; before that the RP is visible but the player sits in the
// unranked Calibrating list.
func TestCalibrationGateExcludesProvisionalPlayers(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	p := seedUser(t, st, "grinder")
	ctx := context.Background()

	play := func(i int) {
		t.Helper()
		if _, _, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: seasonID, EventID: "ev1", Source: "challonge",
			ExternalID: fmt.Sprintf("m%d", i), PlayOrder: int64(i + 1),
			A:      domain.MatchSide{UserID: p.ID, Name: "grinder"},
			B:      domain.MatchSide{Name: "guest"},
			ScoreA: 1,
		}); err != nil {
			t.Fatalf("game %d: %v", i+1, err)
		}
		if _, err := svc.Rebuild(ctx, seasonID); err != nil {
			t.Fatalf("rebuild after game %d: %v", i+1, err)
		}
	}
	for i := 0; i < rating.CalibrationGames-1; i++ {
		play(i)
	}
	board, err := svc.Leaderboard(ctx, seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 0 {
		t.Fatalf("players after %d games = %d, want 0", rating.CalibrationGames-1, board.NumPlayers)
	}
	if board.Everyone.NumPlayers != 1 {
		t.Fatalf("everyone players after %d games = %d, want 1", rating.CalibrationGames-1, board.Everyone.NumPlayers)
	}
	if row := board.Everyone.Bands[0].Players[0]; !row.RatingVisible || !row.Provisional || row.GamesNeeded != 1 {
		t.Errorf("everyone row = %+v, want visible+provisional with 1 game to go", row)
	}
	if len(board.Everyone.Calibrating) != 0 {
		t.Errorf("calibrating after %d games = %d, want 0", rating.CalibrationGames-1, len(board.Everyone.Calibrating))
	}

	play(rating.CalibrationGames - 1)
	board, err = svc.Leaderboard(ctx, seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 1 || board.Everyone.NumPlayers != 1 {
		t.Fatalf("players after %d games = %d/%d, want 1/1", rating.CalibrationGames, board.NumPlayers, board.Everyone.NumPlayers)
	}
	preview := board.Everyone.Bands[0].Players[0]
	if !preview.RatingVisible || preview.Provisional {
		t.Errorf("everyone row after calibration = %+v, want visible and not provisional", preview)
	}
	row := board.Bands[0].Players[0]
	if row.Username != "grinder" || !row.Top10 || row.Games != rating.CalibrationGames {
		t.Errorf("row = %+v", row)
	}
	if row.Wins != rating.CalibrationGames || row.Losses != 0 {
		t.Errorf("record = %d-%d, want %d-0", row.Wins, row.Losses, rating.CalibrationGames)
	}
}

// D74 — the Everyone view ranks the provisional player with the field, but a
// player under five games has no visible RP to rank: they stay in the unranked
// Calibrating list with their countdowns.
func TestEveryoneViewKeepsHiddenPlayersUnranked(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	hidden := seedUser(t, st, "rookie")
	visible := seedUser(t, st, "grinder")
	seedRatings(t, st, seasonID,
		rankRow(hidden.ID, 1180, rating.RatingVisibleGames-3),
		rankRow(visible.ID, 1240, rating.CalibrationGames-1),
	)

	board, err := svc.Leaderboard(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 0 {
		t.Errorf("official players = %d, want 0", board.NumPlayers)
	}
	if board.Everyone.NumPlayers != 1 {
		t.Fatalf("everyone players = %d, want 1 (only the visible RP)", board.Everyone.NumPlayers)
	}
	placed := board.Everyone.Bands[0].Players[0]
	if placed.Username != "grinder" || placed.Rank != 1 || !placed.RatingVisible || !placed.Provisional {
		t.Errorf("placed row = %+v, want the provisional grinder at placement 1", placed)
	}
	if placed.GamesToRating != 0 || placed.GamesNeeded != 1 {
		t.Errorf("grinder countdown = %d/%d, want 0 to RP and 1 to ranked", placed.GamesToRating, placed.GamesNeeded)
	}
	if len(board.Everyone.Calibrating) != 1 {
		t.Fatalf("calibrating = %d, want the hidden rookie", len(board.Everyone.Calibrating))
	}
	waiting := board.Everyone.Calibrating[0]
	if waiting.Username != "rookie" || waiting.Rank != 0 || waiting.RatingVisible || waiting.Provisional {
		t.Errorf("waiting row = %+v, want the unranked, hidden rookie", waiting)
	}
	if waiting.GamesToRating != 3 || waiting.GamesNeeded != rating.CalibrationGames-(rating.RatingVisibleGames-3) {
		t.Errorf("rookie countdown = %d to RP, %d to ranked", waiting.GamesToRating, waiting.GamesNeeded)
	}
}

// AC-R11.2 (the storage side) — every match stores the ±RP it moved each tracked
// side, and those numbers add up to the RP the player actually gained or lost.
// That telescoping is what lets a profile print a history whose ±RP column
// explains the RP above it, and it is why the delta is the difference of the
// two ROUNDED ratings rather than a raw float.
func TestRebuildStoresRPDeltaThatTelescopes(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	alpha := seedUser(t, st, "alpha")
	beta := seedUser(t, st, "beta")

	// A win, a loss to a guest (D34), then another win.
	played := []struct {
		externalID string
		b          domain.MatchSide
		scoreA     float64
		wantSign   int // the sign alpha's stored ±RP must have
	}{
		{"m1", domain.MatchSide{UserID: beta.ID, Name: "beta"}, rating.ScoreWin, 1},
		{"m2", domain.MatchSide{Name: "guest-of-honour"}, rating.ScoreLoss, -1},
		{"m3", domain.MatchSide{UserID: beta.ID, Name: "beta"}, rating.ScoreWin, 1},
	}
	for i, g := range played {
		if _, applied, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: seasonID, EventID: "ev1", Source: "challonge", ExternalID: g.externalID,
			PlayOrder: int64(i + 1),
			A:         domain.MatchSide{UserID: alpha.ID, Name: "alpha"}, B: g.b, ScoreA: g.scoreA,
		}); err != nil || !applied {
			t.Fatalf("record %s: applied=%v err=%v", g.externalID, applied, err)
		}
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	ms, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	sum := 0
	for _, m := range ms {
		want := 1
		if m.ExternalID == "m2" {
			want = -1
		}
		if m.ARPDelta == nil {
			t.Fatalf("%s: alpha's ±RP was not stored", m.ExternalID)
		}
		if *m.ARPDelta*want <= 0 {
			t.Errorf("%s: alpha's ±RP = %d, want a %s number", m.ExternalID, *m.ARPDelta, signName(want))
		}
		sum += *m.ARPDelta
		// A guest is nobody's rating row, so it has no ±RP to report.
		if m.B.UserID == "" && m.BRPDelta != nil {
			t.Errorf("%s: guest side carries ±RP %d, want none", m.ExternalID, *m.BRPDelta)
		}
		if m.B.UserID != "" && m.BRPDelta == nil {
			t.Errorf("%s: beta's ±RP was not stored", m.ExternalID)
		}
	}

	final, err := st.GetPlayerRating(ctx, seasonID, alpha.ID)
	if err != nil {
		t.Fatalf("final rating: %v", err)
	}
	want := rating.DisplayRating(final.Rating) - rating.DisplayRating(rating.BaseRating)
	if sum != want {
		t.Errorf("±RP sum = %d, want %d (the change in alpha's displayed RP)", sum, want)
	}
}

// AC-R9.5 — a rebuild is deterministic, and re-running it is a no-op: the same
// stored matches always produce the same numbers, and nothing moves.
func TestRebuildIsIdempotent(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	seedEvent(t, st, seasonID, "ev1", time.Now())
	for i, score := range []float64{1, 0, 1} {
		if _, _, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: seasonID, EventID: "ev1", Source: "challonge",
			ExternalID: fmt.Sprintf("m%d", i), PlayOrder: int64(i + 1),
			A: domain.MatchSide{UserID: a.ID, Name: "a"},
			B: domain.MatchSide{UserID: b.ID, Name: "b"}, ScoreA: score,
		}); err != nil {
			t.Fatalf("record m%d: %v", i, err)
		}
	}
	first, err := svc.Rebuild(ctx, seasonID)
	if err != nil {
		t.Fatalf("first rebuild: %v", err)
	}
	if len(first.Moved) != 2 || first.Players != 2 {
		t.Fatalf("first rebuild = %+v, want both players moved", first)
	}
	before, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}

	second, err := svc.Rebuild(ctx, seasonID)
	if err != nil {
		t.Fatalf("second rebuild: %v", err)
	}
	if len(second.Moved) != 0 {
		t.Errorf("re-running the rebuild moved %v, want nobody (R10.5)", second.Moved)
	}
	after, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	if len(before) != len(after) {
		t.Fatalf("matches changed across a rebuild: %d -> %d", len(before), len(after))
	}
	for i := range before {
		if !sameDelta(before[i].ARPDelta, after[i].ARPDelta) || !sameDelta(before[i].BRPDelta, after[i].BRPDelta) {
			t.Errorf("match %s ±RP drifted: %v/%v -> %v/%v", before[i].ID,
				before[i].ARPDelta, before[i].BRPDelta, after[i].ARPDelta, after[i].BRPDelta)
		}
	}
}

// AC-R9.5 — the replay runs newest-match-first inside an event: with the same
// two players meeting in the group stage's last round (A beats B, play 27) and
// again in the top-cut final (B beats A, play 2), the top cut still folds first
// because both of Challonge's stages restart their play order at 1. Folding the
// final first leaves A on 1201 and B on 1199, and the final's own ±RP at 12 —
// folding the group match first would leave it at 11.
func TestRebuildFoldsNewestMatchFirst(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	seedEvent(t, st, seasonID, "ev1", time.Now())

	// Recorded in played order — group first, final last — so the fold has to
	// impose the replay order itself (R10.2/D57).
	for _, m := range []struct {
		id    string
		stage string
		order int64
		score float64
	}{
		{"group", domain.StageGroup, 27, rating.ScoreWin},   // A beats B
		{"final", domain.StageBracket, 2, rating.ScoreLoss}, // B beats A
	} {
		if _, _, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: seasonID, EventID: "ev1", Source: "challonge",
			ExternalID: m.id, Stage: m.stage, PlayOrder: m.order,
			A: domain.MatchSide{UserID: a.ID, Name: "a"},
			B: domain.MatchSide{UserID: b.ID, Name: "b"}, ScoreA: m.score,
		}); err != nil {
			t.Fatalf("record %s: %v", m.id, err)
		}
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	ra, err := st.GetPlayerRating(ctx, seasonID, a.ID)
	if err != nil {
		t.Fatalf("a: %v", err)
	}
	rb, err := st.GetPlayerRating(ctx, seasonID, b.ID)
	if err != nil {
		t.Fatalf("b: %v", err)
	}
	if rating.DisplayRating(ra.Rating) != 1201 || rating.DisplayRating(rb.Rating) != 1199 {
		t.Errorf("final-first fold = %d / %d, want 1201 / 1199",
			rating.DisplayRating(ra.Rating), rating.DisplayRating(rb.Rating))
	}
	// A lost the final from the base, so the final's ±RP on A's side is -12.
	// If the group match had been folded first, A would have entered it on 1212
	// and the stored delta would be -11.
	if got := deltaOf(t, st, seasonID, "final"); got != -12 {
		t.Errorf("the final's ±RP = %d, want -12 when the top cut folds first", got)
	}
}

// AC-R9.5/R10.2 — inside a stage the recorded time outranks Challonge's play
// order, so the replay follows when games were actually finished. The group
// match with the LOWER play order is recorded later; folding by play order would
// replay it first and leave the final's ±RP at 11 instead of 12.
func TestRebuildFoldsByRecordedTimeInsideAStage(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	seedEvent(t, st, seasonID, "ev1", time.Now())

	early := time.Date(2026, 10, 17, 7, 0, 0, 0, time.UTC)
	late := early.Add(2 * time.Hour)
	for _, m := range []struct {
		id       string
		order    int64
		score    float64
		playedAt time.Time
	}{
		{"late", 2, rating.ScoreWin, late},     // A beats B, recorded last
		{"early", 27, rating.ScoreLoss, early}, // B beats A, recorded first
	} {
		if _, _, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: seasonID, EventID: "ev1", Source: "challonge",
			ExternalID: m.id, Stage: domain.StageGroup, PlayOrder: m.order,
			PlayedAt: m.playedAt,
			A:        domain.MatchSide{UserID: a.ID, Name: "a"},
			B:        domain.MatchSide{UserID: b.ID, Name: "b"}, ScoreA: m.score,
		}); err != nil {
			t.Fatalf("record %s: %v", m.id, err)
		}
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if got := deltaOf(t, st, seasonID, "late"); got != 12 {
		t.Errorf("the last-recorded match's ±RP = %d, want 12 (recorded time folds first)", got)
	}
}

// AC-R8.7/D70 — the point margin scales the swing. A 4–3 between equals moves
// both sides by 7.5 (displayed +8 / −7 because each number rounds on its own);
// a 4–0 moves the full 12. The coefficient is shared, so every game stays
// zero-sum, and a row with no score keeps the unweighted behaviour.
func TestRebuildScalesByPointMargin(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	closeA := seedUser(t, st, "close_a")
	closeB := seedUser(t, st, "close_b")
	blowA := seedUser(t, st, "blow_a")
	blowB := seedUser(t, st, "blow_b")
	seedEvent(t, st, seasonID, "ev1", time.Now())

	for _, m := range []struct {
		id               string
		a, b             domain.User
		aPoints, bPoints int
	}{
		{"close", closeA, closeB, 4, 3}, // 4–3
		{"blowout", blowA, blowB, 4, 0}, // 4–0
	} {
		if _, _, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: seasonID, EventID: "ev1", Source: "challonge",
			ExternalID: m.id, Stage: domain.StageGroup, PlayOrder: 1,
			APoints: m.aPoints, BPoints: m.bPoints,
			A:      domain.MatchSide{UserID: m.a.ID, Name: m.a.Username},
			B:      domain.MatchSide{UserID: m.b.ID, Name: m.b.Username},
			ScoreA: rating.ScoreWin,
		}); err != nil {
			t.Fatalf("record %s: %v", m.id, err)
		}
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	for _, m := range []struct {
		id        string
		a, b      domain.User
		wantA     int
		wantB     int
		wantDelta int
	}{
		{"close", closeA, closeB, 1208, 1193, 8},
		{"blowout", blowA, blowB, 1212, 1188, 12},
	} {
		ra, err := st.GetPlayerRating(ctx, seasonID, m.a.ID)
		if err != nil {
			t.Fatalf("%s: %v", m.id, err)
		}
		rb, err := st.GetPlayerRating(ctx, seasonID, m.b.ID)
		if err != nil {
			t.Fatalf("%s: %v", m.id, err)
		}
		if rating.DisplayRating(ra.Rating) != m.wantA || rating.DisplayRating(rb.Rating) != m.wantB {
			t.Errorf("%s ratings = %d / %d, want %d / %d",
				m.id, rating.DisplayRating(ra.Rating), rating.DisplayRating(rb.Rating), m.wantA, m.wantB)
		}
		if got := deltaOf(t, st, seasonID, m.id); got != m.wantDelta {
			t.Errorf("%s ±RP = %d, want %d", m.id, got, m.wantDelta)
		}
	}
	// The stored margin survives the round trip (the re-sync reads it back).
	ms, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	for _, m := range ms {
		if m.ExternalID == "close" && (m.APoints != 4 || m.BPoints != 3) {
			t.Errorf("close score = %d–%d, want 4–3", m.APoints, m.BPoints)
		}
		if m.ExternalID == "blowout" && (m.APoints != 4 || m.BPoints != 0) {
			t.Errorf("blowout score = %d–%d, want 4–0", m.APoints, m.BPoints)
		}
	}
}

// AC-R9.5 — a rebuild after a later event leaves the earlier event's
// contribution alone: the season is a fold, not a running total that decays.
func TestRebuildKeepsEarlierEventsIntact(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	seedEvent(t, st, seasonID, "ev1", time.Now().Add(-48*time.Hour))
	seedEvent(t, st, seasonID, "ev2", time.Now())

	if _, _, err := svc.RecordResult(ctx, ApplyInput{
		SeasonID: seasonID, EventID: "ev1", Source: "challonge", ExternalID: "m1",
		PlayOrder: 1, A: domain.MatchSide{UserID: a.ID, Name: "a"},
		B: domain.MatchSide{UserID: b.ID, Name: "b"}, ScoreA: rating.ScoreWin,
	}); err != nil {
		t.Fatalf("record m1: %v", err)
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	early := deltaOf(t, st, seasonID, "m1")
	ratingAfterEarly := displayOf(t, st, seasonID, a.ID)

	// A later event runs; its matches fold on top of the earlier ones.
	if _, _, err := svc.RecordResult(ctx, ApplyInput{
		SeasonID: seasonID, EventID: "ev2", Source: "challonge", ExternalID: "m2",
		PlayOrder: 1, A: domain.MatchSide{UserID: a.ID, Name: "a"},
		B: domain.MatchSide{UserID: b.ID, Name: "b"}, ScoreA: rating.ScoreLoss,
	}); err != nil {
		t.Fatalf("record m2: %v", err)
	}
	if _, err := svc.Rebuild(ctx, seasonID); err != nil {
		t.Fatalf("rebuild after ev2: %v", err)
	}
	if got := deltaOf(t, st, seasonID, "m1"); got != early {
		t.Errorf("ev1's ±RP changed after ev2: %d -> %d", early, got)
	}
	// And ev2 is folded against the rating ev1 produced, not against the base:
	// a lost it, so a is below where the first event left them.
	if after := displayOf(t, st, seasonID, a.ID); after >= ratingAfterEarly {
		t.Errorf("a after losing ev2 = %d, want below the %d ev1 left them at", after, ratingAfterEarly)
	}
}

// AC-R9.5 — the season is derived from the matches, so removing one and
// rebuilding moves exactly the two players it involved.
func TestRebuildAfterAMatchIsRemoved(t *testing.T) {
	st := store.NewMemoryStore()
	svc := NewService(st)
	ctx := context.Background()
	season, err := st.CreateSeason(ctx, domain.Season{
		ID: id.New(), Name: "S1",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("seed season: %v", err)
	}
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	c := seedUser(t, st, "c")
	seedEvent(t, st, season.ID, "ev1", time.Now())

	// m1 is the group match, folded LAST; m2 and m3 are the top cut, folded
	// before it. Removing m1 therefore cannot reach c, whose two matches were
	// already replayed before m1 was ever touched.
	for _, m := range []struct {
		id    string
		order int64
		a, b  domain.MatchSide
	}{
		{"m1", 1, domain.MatchSide{UserID: a.ID, Name: "a"}, domain.MatchSide{UserID: b.ID, Name: "b"}},
		{"m2", 2, domain.MatchSide{UserID: a.ID, Name: "a"}, domain.MatchSide{UserID: c.ID, Name: "c"}},
		{"m3", 3, domain.MatchSide{UserID: b.ID, Name: "b"}, domain.MatchSide{UserID: c.ID, Name: "c"}},
	} {
		if _, _, err := svc.RecordResult(ctx, ApplyInput{
			SeasonID: season.ID, EventID: "ev1", Source: "challonge",
			ExternalID: m.id, PlayOrder: m.order,
			A: m.a, B: m.b, ScoreA: rating.ScoreWin,
		}); err != nil {
			t.Fatalf("record %s: %v", m.id, err)
		}
	}
	if _, err := svc.Rebuild(ctx, season.ID); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	cBefore := displayOf(t, st, season.ID, c.ID)

	// Hiding one match from the replay is exactly what deleting its row does.
	hidden := hiddenMatch{Store: st, id: matchID(t, st, season.ID, "m1")}
	report, err := NewService(hidden).Rebuild(ctx, season.ID)
	if err != nil {
		t.Fatalf("rebuild without m1: %v", err)
	}
	moved := map[string]bool{}
	for _, uid := range report.Moved {
		moved[uid] = true
	}
	if len(report.Moved) != 2 || !moved[a.ID] || !moved[b.ID] {
		t.Errorf("rebuild moved %v, want exactly a and b — the two players m1 involved", report.Moved)
	}
	if after := displayOf(t, st, season.ID, c.ID); after != cBefore {
		t.Errorf("c's RP changed (%d -> %d) although no match of theirs was touched", cBefore, after)
	}
}

// hiddenMatch is a store that forgets one match — what a delete would look
// like to the replay, which only ever reads ListMatchesBySeason.
type hiddenMatch struct {
	store.Store
	id string
}

func (h hiddenMatch) ListMatchesBySeason(ctx context.Context, seasonID string) ([]domain.MatchResult, error) {
	all, err := h.Store.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.MatchResult, 0, len(all))
	for _, m := range all {
		if m.ID != h.id {
			out = append(out, m)
		}
	}
	return out, nil
}

func matchID(t *testing.T, st *store.MemoryStore, seasonID, externalID string) string {
	t.Helper()
	ms, err := st.ListMatchesBySeason(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	for _, m := range ms {
		if m.ExternalID == externalID {
			return m.ID
		}
	}
	t.Fatalf("no match %q in season %s", externalID, seasonID)
	return ""
}

func displayOf(t *testing.T, st store.Store, seasonID, userID string) int {
	t.Helper()
	r, err := st.GetPlayerRating(context.Background(), seasonID, userID)
	if err != nil {
		t.Fatalf("rating %s: %v", userID, err)
	}
	return rating.DisplayRating(r.Rating)
}

func deltaOf(t *testing.T, st store.Store, seasonID, externalID string) int {
	t.Helper()
	ms, err := st.ListMatchesBySeason(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	for _, m := range ms {
		if m.ExternalID == externalID && m.ARPDelta != nil {
			return *m.ARPDelta
		}
	}
	t.Fatalf("no ±RP stored for %s", externalID)
	return 0
}

func sameDelta(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// seedEvent writes a season's event, which is the rebuild's outer loop (R9.5).
func seedEvent(t *testing.T, st *store.MemoryStore, seasonID, eventID string, date time.Time) {
	t.Helper()
	if _, err := st.CreateEvent(context.Background(), domain.Event{
		ID: eventID, SeasonID: seasonID, Name: eventID, Date: date,
		Status: domain.EventStatusCompleted, DeckSize: 1, IsRated: true,
	}); err != nil {
		t.Fatalf("seed event %s: %v", eventID, err)
	}
}

func signName(sign int) string {
	if sign < 0 {
		return "negative"
	}
	return "positive"
}
