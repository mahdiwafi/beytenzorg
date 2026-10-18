package profile

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/media"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

type fixture struct {
	svc    *Service
	board  *standings.Service
	st     *store.MemoryStore
	season domain.Season
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	st := store.NewMemoryStore()
	sn, err := st.CreateSeason(context.Background(), domain.Season{
		ID: id.New(), Name: "2026-1",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("seed season: %v", err)
	}
	board := standings.NewService(st)
	return fixture{svc: NewService(st, board), board: board, st: st, season: sn}
}

func (f fixture) user(t *testing.T, username string) domain.User {
	t.Helper()
	u := domain.User{
		ID: id.New(), Email: username + "@example.com",
		Username: username, Role: domain.RoleParticipant,
	}
	if err := f.st.CreateUser(context.Background(), u); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
	return u
}

func (f fixture) event(t *testing.T, name string) domain.Event {
	t.Helper()
	return f.eventAt(t, name, time.Now())
}

func (f fixture) eventAt(t *testing.T, name string, date time.Time) domain.Event {
	t.Helper()
	ev, err := f.st.CreateEvent(context.Background(), domain.Event{
		ID: id.New(), SeasonID: f.season.ID, Name: name,
		Date: date, Status: domain.EventStatusCompleted,
		DeckSize: 1, IsRated: true,
	})
	if err != nil {
		t.Fatalf("seed event %s: %v", name, err)
	}
	return ev
}

// rank writes a season rating straight to the store — the profile reads the
// board, so the tests only need the numbers on it, not the games behind them.
// Season ratings are replaced wholesale (D59), so the new row is appended to
// the season's own rows rather than written on its own.
func (f fixture) rank(t *testing.T, username string, rp float64, games, wins, losses, draws int) domain.User {
	t.Helper()
	ctx := context.Background()
	u := f.user(t, username)
	rows, err := f.st.ListSeasonRatings(ctx, f.season.ID)
	if err != nil {
		t.Fatalf("seed rating %s: %v", username, err)
	}
	rows = append(rows, domain.PlayerRating{
		SeasonID: f.season.ID, UserID: u.ID, Rating: rp,
		Games: games, Wins: wins, Losses: losses, Draws: draws, UpdatedAt: time.Now(),
	})
	if err := f.st.ReplaceSeasonRatings(ctx, f.season.ID, rows); err != nil {
		t.Fatalf("seed rating %s: %v", username, err)
	}
	return u
}

// play records a real rated match into the season and rebuilds, so the ±RP the
// history reads is the engine's own arithmetic rather than something the test
// made up. playOrder is the bracket's ordering of the match (R10.2).
func (f fixture) play(t *testing.T, eventID string, a, b domain.MatchSide, scoreA float64, playOrder int64) {
	t.Helper()
	f.playStaged(t, eventID, a, b, scoreA, "", playOrder)
}

// playStaged also sets the match's stage, the ordering key that outranks a
// stage's own play order (D57).
func (f fixture) playStaged(t *testing.T, eventID string, a, b domain.MatchSide, scoreA float64, stage string, playOrder int64) {
	t.Helper()
	f.playRecorded(t, eventID, a, b, scoreA, stage, playOrder, time.Time{}, 0, 0)
}

// playRecorded also carries when the bracket recorded the result — the first
// ordering key inside a stage (R11.2).
func (f fixture) playRecorded(t *testing.T, eventID string, a, b domain.MatchSide, scoreA float64, stage string, playOrder int64, playedAt time.Time, aPoints, bPoints int) {
	t.Helper()
	ctx := context.Background()
	if _, applied, err := f.board.RecordResult(ctx, standings.ApplyInput{
		SeasonID: f.season.ID, EventID: eventID, Source: "challonge", ExternalID: id.New(),
		A: a, B: b, ScoreA: scoreA, Stage: stage, PlayOrder: playOrder, PlayedAt: playedAt,
		APoints: aPoints, BPoints: bPoints,
	}); err != nil || !applied {
		t.Fatalf("play %s vs %s: applied=%v err=%v", a.Name, b.Name, applied, err)
	}
	if _, err := f.board.Rebuild(ctx, f.season.ID); err != nil {
		t.Fatalf("rebuild after %s vs %s: %v", a.Name, b.Name, err)
	}
}

// AC-R11.1/D72 — a ranked player's card carries RP, record, win % and rank;
// a provisional player (five to fourteen games) carries the RP but no rank or
// band; a player under five games carries neither RP nor rank, only the games
// still needed. All three come out of the same call.
func TestProfileCalibratedProvisionalAndHidden(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	leader := f.rank(t, "leader", 1400, 18, 14, 4, 0)
	mid := f.rank(t, "mid", 1300, 16, 12, 4, 0)
	low := f.rank(t, "low", 1100, 15, 3, 12, 0)
	provisional := f.rank(t, "provisional", 1600, rating.CalibrationGames-3, 9, 3, 0)
	hidden := f.rank(t, "hidden", 1500, rating.RatingVisibleGames-3, 1, 1, 0)

	cases := []struct {
		name       string
		user       domain.User
		wantRank   int
		wantBand   string
		wantRating float64
		wantWinPct int
	}{
		{"rank 1 sits in the top band", leader, 1, standings.BandLabelTop20, 1400, 78},
		{"rank 2 falls in the second band", mid, 2, standings.BandLabelTop60, 1300, 75},
		{"the last player is only a participant", low, 3, standings.BandLabelParticipant, 1100, 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := f.svc.Profile(ctx, f.season.ID, tc.user.ID)
			if err != nil {
				t.Fatalf("profile: %v", err)
			}
			if !p.Calibrated || !p.RatingVisible || p.Provisional {
				t.Fatalf("calibrated/visible/provisional = %v/%v/%v, want true/true/false",
					p.Calibrated, p.RatingVisible, p.Provisional)
			}
			if p.Rank != tc.wantRank || p.Band != tc.wantBand {
				t.Errorf("rank/band = %d/%q, want %d/%q", p.Rank, p.Band, tc.wantRank, tc.wantBand)
			}
			if p.Rating != tc.wantRating {
				t.Errorf("rating = %v, want %v (the board's own number)", p.Rating, tc.wantRating)
			}
			if p.WinPercent != tc.wantWinPct {
				t.Errorf("win %% = %d, want %d", p.WinPercent, tc.wantWinPct)
			}
			if p.GamesNeeded != 0 || p.GamesToRating != 0 {
				t.Errorf("games needed/to-rating = %d/%d, want 0/0 once calibrated",
					p.GamesNeeded, p.GamesToRating)
			}
			if p.Username != tc.user.Username || p.Season.ID != f.season.ID {
				t.Errorf("profile names %q in season %q, want %q in %q",
					p.Username, p.Season.ID, tc.user.Username, f.season.ID)
			}
		})
	}

	// The provisional player sits on more RP than the rank-1 player: the
	// number is shown, but it must not buy a rank or a band (D72).
	pp, err := f.svc.Profile(ctx, f.season.ID, provisional.ID)
	if err != nil {
		t.Fatalf("provisional profile: %v", err)
	}
	if pp.Calibrated || pp.Provisional != true || pp.RatingVisible != true {
		t.Errorf("provisional flags = calibrated %v, provisional %v, visible %v; want false/true/true",
			pp.Calibrated, pp.Provisional, pp.RatingVisible)
	}
	if pp.Rating != 1600 || pp.Rank != 0 || pp.Band != "" {
		t.Errorf("provisional card = %v/%d/%q, want 1600 with no rank or band", pp.Rating, pp.Rank, pp.Band)
	}
	if pp.GamesNeeded != 3 || pp.GamesToRating != 0 {
		t.Errorf("provisional games needed/to-rating = %d/%d, want 3/0", pp.GamesNeeded, pp.GamesToRating)
	}
	if pp.Games != rating.CalibrationGames-3 {
		t.Errorf("games = %d, want %d", pp.Games, rating.CalibrationGames-3)
	}

	// Under five games there is no RP yet — not even on the player's own card.
	hp, err := f.svc.Profile(ctx, f.season.ID, hidden.ID)
	if err != nil {
		t.Fatalf("hidden profile: %v", err)
	}
	if hp.Calibrated || hp.Provisional || hp.RatingVisible {
		t.Errorf("hidden flags = calibrated %v, provisional %v, visible %v; want false/false/false",
			hp.Calibrated, hp.Provisional, hp.RatingVisible)
	}
	if hp.Rating != 0 || hp.Rank != 0 || hp.Band != "" {
		t.Errorf("hidden card = %v/%d/%q, want no RP, rank or band", hp.Rating, hp.Rank, hp.Band)
	}
	if hp.GamesToRating != 3 || hp.GamesNeeded != rating.CalibrationGames-(rating.RatingVisibleGames-3) {
		t.Errorf("hidden games to-rating/needed = %d/%d, want 3/%d",
			hp.GamesToRating, hp.GamesNeeded, rating.CalibrationGames-(rating.RatingVisibleGames-3))
	}
}

// The same call answers for anyone; an unknown player or season is a 404, not
// an empty card.
func TestProfileUnknownPlayerAndSeason(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Profile(context.Background(), f.season.ID, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown player: got %v, want ErrNotFound", err)
	}
	known := f.user(t, "known")
	if _, err := f.svc.Profile(context.Background(), "no-such-season", known.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown season: got %v, want ErrNotFound", err)
	}
}

// AC-R11.2 — the history is newest first, names the opponent (a guest's bracket
// name counts), carries the event and the date, and its ±RP adds up to the RP
// the player actually holds.
func TestHistoryTelescopesToThePlayersRP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ev := f.event(t, "Ranked Cup")
	me := f.user(t, "me")
	rival := f.user(t, "rival")
	guest := domain.MatchSide{Name: "guest-entry"}

	f.play(t, ev.ID, domain.MatchSide{UserID: me.ID, Name: "me"}, domain.MatchSide{UserID: rival.ID, Name: "rival"}, rating.ScoreWin, 1)
	f.play(t, ev.ID, domain.MatchSide{UserID: me.ID, Name: "me"}, guest, rating.ScoreLoss, 2)
	// A match I am not in: not my history.
	f.play(t, ev.ID, domain.MatchSide{UserID: rival.ID, Name: "rival"}, guest, rating.ScoreWin, 3)

	// A match that predates the rebuild model: written straight to the store, it
	// carries no ±RP and moved nobody's RP. Its play_order is 0, so it is the
	// oldest thing in the event and pins itself last (D57's ordering).
	if err := f.st.RecordMatch(ctx, domain.MatchResult{
		ID: id.New(), SeasonID: f.season.ID, EventID: ev.ID, Source: "seed", ExternalID: id.New(),
		A: domain.MatchSide{UserID: me.ID, Name: "me"}, B: domain.MatchSide{Name: "old-guest"},
		ScoreA: rating.ScoreWin, CreatedAt: time.Now().Add(-30 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("seed old match: %v", err)
	}

	entries, err := f.svc.History(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("history = %d rows, want 3 (the rival-vs-guest match is not mine)", len(entries))
	}
	if entries[len(entries)-1].Opponent != "old-guest" {
		t.Errorf("last row's opponent = %q, want the oldest match (old-guest)", entries[len(entries)-1].Opponent)
	}
	for i, e := range entries {
		if i > 0 && entries[i-1].Date.Before(e.Date) {
			t.Errorf("row %d is newer than row %d: history is not newest-first", i-1, i)
		}
		if e.EventName != "Ranked Cup" || e.EventID != ev.ID {
			t.Errorf("row %d event = %q/%q, want Ranked Cup", i, e.EventName, e.EventID)
		}
		if e.Date.IsZero() {
			t.Errorf("row %d has no date", i)
		}
	}

	newest := entries[0]
	if newest.Result != ResultLoss || newest.Opponent != "guest-entry" || newest.OpponentUserID != "" {
		t.Errorf("newest row = %+v, want a loss to the guest's bracket name", newest)
	}
	if newest.RPDelta == nil || *newest.RPDelta >= 0 {
		t.Errorf("a loss stored ±RP %v, want a negative number", newest.RPDelta)
	}
	rivalRow := entries[1]
	if rivalRow.Result != ResultWin || rivalRow.Opponent != "rival" || rivalRow.OpponentUserID != rival.ID {
		t.Errorf("row 1 = %+v, want a win naming the rival's username", rivalRow)
	}
	// The oldest row was stored before a match carried its ±RP: it has none to
	// show, which is the null the client renders as a dash — never a guess.
	if oldest := entries[2]; oldest.RPDelta != nil {
		t.Errorf("a match stored without ±RP came back with %d", *oldest.RPDelta)
	}

	// The ±RP column explains the RP on the card: the season opens at the base
	// rating, and every stored delta moved the player from there.
	sum := 0
	for _, e := range entries {
		if e.RPDelta != nil {
			sum += *e.RPDelta
		}
	}
	// The player is still calibrating, so read the number off their season row
	// rather than the card: it is the change in their RP that has to match.
	r, err := f.st.GetPlayerRating(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("season rating: %v", err)
	}
	want := rating.DisplayRating(r.Rating) - rating.DisplayRating(rating.BaseRating)
	if sum != want {
		t.Errorf("±RP sum = %d, want %d (the change in me's RP)", sum, want)
	}

	// A player who has never played has an empty history, not an error.
	fresh := f.user(t, "fresh")
	none, err := f.svc.History(ctx, f.season.ID, fresh.ID)
	if err != nil {
		t.Fatalf("fresh history: %v", err)
	}
	if len(none) != 0 {
		t.Errorf("fresh history = %d rows, want 0", len(none))
	}
	if _, err := f.svc.History(ctx, f.season.ID, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown player's history: got %v, want ErrNotFound", err)
	}
}

// R11.2 — each row prints the game's score from the reader's side: a 4–3 win
// reads 4–3 on the winner's page and 3–4 on the opponent's.
func TestHistoryShowsTheScoreFromThePlayersSide(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ev := f.event(t, "Ranked Cup")
	me := f.user(t, "me")
	rival := f.user(t, "rival")
	f.playRecorded(t, ev.ID,
		domain.MatchSide{UserID: me.ID, Name: "me"},
		domain.MatchSide{UserID: rival.ID, Name: "rival"},
		rating.ScoreWin, "", 1, time.Time{}, 4, 3)

	entries, err := f.svc.History(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(entries) != 1 || entries[0].PointsFor != 4 || entries[0].PointsAgainst != 3 {
		t.Fatalf("winner's row = %+v, want the score 4–3", entries)
	}
	rivalEntries, err := f.svc.History(ctx, f.season.ID, rival.ID)
	if err != nil {
		t.Fatalf("rival history: %v", err)
	}
	if len(rivalEntries) != 1 || rivalEntries[0].PointsFor != 3 || rivalEntries[0].PointsAgainst != 4 {
		t.Fatalf("loser's row = %+v, want the same match as 3–4", rivalEntries)
	}
}

// The history reads in the order the season is rated (D57), not the order the
// sync inserted rows: events newest-first, and inside an event the bracket's
// play order descending — the final before the group stage. Each row is dated
// with the event's day, not with the moment the sync ran.
func TestHistoryFollowsTheRatingOrder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	me := f.user(t, "me")
	rival := f.user(t, "rival")
	mySide := domain.MatchSide{UserID: me.ID, Name: "me"}
	theirSide := domain.MatchSide{UserID: rival.ID, Name: "rival"}

	june := time.Date(2026, 6, 14, 10, 0, 0, 0, time.UTC)
	july := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
	early := f.eventAt(t, "June Cup", june)
	late := f.eventAt(t, "July Cup", july)

	// The July matches are recorded first and the June event last, so sorting
	// by insertion time would put June first — the first bug this test pins.
	// The play orders are Challonge's own: the top cut restarts at 1, so the
	// final (15) and semifinal (7) carry lower numbers than the group stage's
	// last round (27). The stage must outrank them — the second bug.
	f.playStaged(t, late.ID, mySide, theirSide, rating.ScoreWin, domain.StageBracket, 15) // July, final
	f.playStaged(t, late.ID, mySide, theirSide, rating.ScoreWin, domain.StageBracket, 7)  // July, semifinal
	f.playStaged(t, late.ID, mySide, theirSide, rating.ScoreLoss, domain.StageGroup, 27)  // July, last group round
	f.playStaged(t, early.ID, mySide, theirSide, rating.ScoreWin, domain.StageGroup, 7)   // June, synced last

	entries, err := f.svc.History(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(entries) != 4 {
		t.Fatalf("history = %d rows, want 4", len(entries))
	}
	want := []struct {
		event     string
		stage     string
		playOrder int64
		date      time.Time
	}{
		{"July Cup", domain.StageBracket, 15, july},
		{"July Cup", domain.StageBracket, 7, july},
		{"July Cup", domain.StageGroup, 27, july},
		{"June Cup", domain.StageGroup, 7, june},
	}
	for i, w := range want {
		if entries[i].EventName != w.event || entries[i].Stage != w.stage || entries[i].PlayOrder != w.playOrder {
			t.Errorf("row %d = %s/%s/play %d, want %s/%s/play %d",
				i, entries[i].EventName, entries[i].Stage, entries[i].PlayOrder,
				w.event, w.stage, w.playOrder)
		}
		if !entries[i].Date.Equal(w.date) {
			t.Errorf("row %d date = %v, want the event's date %v",
				i, entries[i].Date, w.date)
		}
	}
}

// The recorded time orders a stage's rows, and the page can print it: a match
// finished last is listed first even when its play order is lower, exactly as
// the rebuild folded it (R11.2).
func TestHistoryFollowsRecordedTimeInsideAStage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	me := f.user(t, "me")
	rival := f.user(t, "rival")
	mySide := domain.MatchSide{UserID: me.ID, Name: "me"}
	theirSide := domain.MatchSide{UserID: rival.ID, Name: "rival"}
	ev := f.eventAt(t, "October Cup", time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC))

	early := time.Date(2026, 10, 17, 7, 0, 0, 0, time.UTC)
	middle := early.Add(time.Hour)
	late := middle.Add(time.Hour)
	f.playRecorded(t, ev.ID, mySide, theirSide, rating.ScoreWin, domain.StageGroup, 5, early, 0, 0)
	f.playRecorded(t, ev.ID, mySide, theirSide, rating.ScoreLoss, domain.StageGroup, 9, middle, 0, 0)
	f.playRecorded(t, ev.ID, mySide, theirSide, rating.ScoreWin, domain.StageGroup, 1, late, 0, 0)

	entries, err := f.svc.History(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	want := []struct {
		playOrder int64
		playedAt  time.Time
	}{
		{1, late},
		{9, middle},
		{5, early},
	}
	if len(entries) != len(want) {
		t.Fatalf("history = %d rows, want %d", len(entries), len(want))
	}
	for i, w := range want {
		if entries[i].PlayOrder != w.playOrder || !entries[i].PlayedAt.Equal(w.playedAt) {
			t.Errorf("row %d = play %d at %v, want play %d at %v",
				i, entries[i].PlayOrder, entries[i].PlayedAt, w.playOrder, w.playedAt)
		}
	}
}

// Two events on the same day stay grouped instead of interleaving by play
// order alone: the history walks the fold's day-grouped order backwards, so
// one tournament's final never lands between another tournament's rows.
func TestHistoryKeepsSameDayEventsTogether(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	me := f.user(t, "me")
	rival := f.user(t, "rival")
	mySide := domain.MatchSide{UserID: me.ID, Name: "me"}
	theirSide := domain.MatchSide{UserID: rival.ID, Name: "rival"}

	day := time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC)
	cupA := f.eventAt(t, "Cup A", day)
	cupB := f.eventAt(t, "Cup B", day)

	// Recorded interleaved, so insertion order cannot produce the answer.
	f.play(t, cupA.ID, mySide, theirSide, rating.ScoreWin, 1)
	f.play(t, cupB.ID, mySide, theirSide, rating.ScoreWin, 2)
	f.play(t, cupA.ID, mySide, theirSide, rating.ScoreWin, 2)
	f.play(t, cupB.ID, mySide, theirSide, rating.ScoreWin, 1)

	entries, err := f.svc.History(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	// The fold orders same-day events by id ascending, so the history — the
	// same order read backwards — puts the larger id first.
	high, low := cupA.ID, cupB.ID
	if high < low {
		high, low = low, high
	}
	want := []struct {
		eventID   string
		playOrder int64
	}{
		{high, 2}, {high, 1}, {low, 2}, {low, 1},
	}
	if len(entries) != len(want) {
		t.Fatalf("history = %d rows, want %d", len(entries), len(want))
	}
	for i, w := range want {
		if entries[i].EventID != w.eventID || entries[i].PlayOrder != w.playOrder {
			t.Errorf("row %d = %s/play %d, want %s/play %d",
				i, entries[i].EventID, entries[i].PlayOrder, w.eventID, w.playOrder)
		}
	}
}

// AC-R11.3 — an avatar is validated exactly like a deck photo, a rejected
// upload leaves the previous one in place, and a player with no avatar has
// none at all (the API serves that as 404).
func TestSetAvatarValidatesAndReplaces(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	me := f.user(t, "me")

	p, err := f.svc.Profile(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if p.AvatarPath != "" {
		t.Errorf("avatar path = %q, want empty before an upload", p.AvatarPath)
	}
	if _, _, err := f.svc.Avatar(ctx, me.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("avatar before upload: got %v, want ErrNotFound", err)
	}

	if err := f.svc.SetAvatar(ctx, me.ID, []byte("definitely not an image")); !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("non-image: got %v, want ErrInvalidImage", err)
	}
	if err := f.svc.SetAvatar(ctx, me.ID, make([]byte, media.MaxImageBytes+1)); !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("oversized: got %v, want ErrInvalidImage", err)
	}
	if _, _, err := f.svc.Avatar(ctx, me.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rejected uploads stored something: %v", err)
	}

	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x0, 0x1, 0x2, 0x3}
	if err := f.svc.SetAvatar(ctx, me.ID, png); err != nil {
		t.Fatalf("upload: %v", err)
	}
	got, ct, err := f.svc.Avatar(ctx, me.ID)
	if err != nil {
		t.Fatalf("avatar after upload: %v", err)
	}
	if ct != "image/png" || len(got) != len(png) {
		t.Errorf("avatar = %d bytes of %q, want the png that was uploaded", len(got), ct)
	}
	p, err = f.svc.Profile(ctx, f.season.ID, me.ID)
	if err != nil {
		t.Fatalf("profile after upload: %v", err)
	}
	if want := "/api/users/" + me.ID + "/avatar"; p.AvatarPath != want {
		t.Errorf("avatar path = %q, want %q", p.AvatarPath, want)
	}

	// A replacement wins, and a rejected replacement leaves it alone.
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x0, 0x10}
	if err := f.svc.SetAvatar(ctx, me.ID, jpeg); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if err := f.svc.SetAvatar(ctx, me.ID, []byte("still not an image")); !errors.Is(err, domain.ErrInvalidImage) {
		t.Fatalf("bad replacement: got %v, want ErrInvalidImage", err)
	}
	got, ct, err = f.svc.Avatar(ctx, me.ID)
	if err != nil {
		t.Fatalf("avatar after replacement: %v", err)
	}
	if ct != "image/jpeg" || len(got) != len(jpeg) {
		t.Errorf("avatar = %d bytes of %q, want the replaced jpeg", len(got), ct)
	}

	if err := f.svc.SetAvatar(ctx, "nobody", png); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("avatar for an unknown account: got %v, want ErrNotFound", err)
	}
}
