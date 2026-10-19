package ratingsync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/bracket"
	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/standings"
)

// fakeBracket stands in for Challonge: the sync's only view of the bracket.
type fakeBracket struct {
	ev   domain.Event
	view bracket.EventMatchesView
	err  error
}

func (f *fakeBracket) ListEventMatches(context.Context, string) (domain.Event, bracket.EventMatchesView, error) {
	return f.ev, f.view, f.err
}

func newSync(t *testing.T) (*Service, *store.MemoryStore, domain.Event, *fakeBracket) {
	t.Helper()
	ctx := context.Background()
	st := store.NewMemoryStore()
	sn, err := st.CreateSeason(ctx, domain.Season{
		ID: id.New(), Name: "S1",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("seed season: %v", err)
	}
	ev, err := st.CreateEvent(ctx, domain.Event{
		ID: id.New(), SeasonID: sn.ID, Name: "Jumat", Date: time.Now(),
		Status: domain.EventStatusCompleted,
	})
	if err != nil {
		t.Fatalf("seed event: %v", err)
	}
	src := &fakeBracket{ev: ev}
	return NewService(st, src, standings.NewService(st)), st, ev, src
}

// link registers a user and ties them to a Challonge participant id — the link
// the admin creates by scanning their QR (R6). pid "" simulates a participant
// the admin added to Challonge by hand: no link, so a guest (D34).
func link(t *testing.T, st *store.MemoryStore, ev domain.Event, username, pid string) domain.User {
	t.Helper()
	ctx := context.Background()
	u := domain.User{ID: id.New(), Email: username + "@example.com", Username: username, Role: domain.RoleParticipant}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
	if _, err := st.CreateRegistration(ctx, domain.Registration{
		ID: id.New(), EventID: ev.ID, UserID: u.ID,
		Status: domain.RegStatusAddedToBracket, ChallongeParticipantID: pid,
		ProofCode: id.New(), CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed registration %s: %v", username, err)
	}
	return u
}

func side(id, name string) *bracket.MatchPlayer { return &bracket.MatchPlayer{ID: id, Name: name} }

func complete(id, winner string, p1, p2 *bracket.MatchPlayer) bracket.MatchRow {
	return bracket.MatchRow{ID: id, State: bracket.MatchComplete, Winner: winner, Player1: p1, Player2: p2}
}

func ratingOf(t *testing.T, st *store.MemoryStore, seasonID, userID string) domain.PlayerRating {
	t.Helper()
	r, err := st.GetPlayerRating(context.Background(), seasonID, userID)
	if err != nil {
		t.Fatalf("rating of %s: %v", userID, err)
	}
	return r
}

// AC-R10.1 — a finished match between two linked players moves both ratings and
// lands on the season as a Challonge-sourced match.
func TestSyncAppliesCompletedMatch(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	bo := link(t, st, ev, "bo", "22")
	row := complete("7001", bracket.WinnerPlayer1, side("11", "ava"), side("22", "bo"))
	row.Stage = domain.StageBracket
	row.PlayOrder = 150 // the final
	playedAt := time.Date(2026, 10, 17, 7, 20, 47, 0, time.UTC)
	row.PlayedAt = &playedAt // the bracket's timestamps.updated_at
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches:    []bracket.MatchRow{row},
	}

	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Matches != 1 || stats.Completed != 1 || stats.Applied != 1 {
		t.Fatalf("stats = %+v, want 1 match / 1 completed / 1 applied", stats)
	}
	if stats.AlreadyRated != 0 || stats.Skipped != 0 || stats.Players != 2 || len(stats.Guests) != 0 {
		t.Fatalf("stats = %+v, want no skips, 2 players, no guests", stats)
	}
	// First game each, at the constant K=24 against an even opponent → ±12.
	if got := ratingOf(t, st, ev.SeasonID, ava.ID); got.Rating != 1212 || got.Wins != 1 || got.Games != 1 {
		t.Fatalf("ava = %+v, want 1212 W1 G1", got)
	}
	if got := ratingOf(t, st, ev.SeasonID, bo.ID); got.Rating != 1188 || got.Losses != 1 {
		t.Fatalf("bo = %+v, want 1188 L1", got)
	}

	matches, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(matches) != 1 || matches[0].Source != sourceChallonge || matches[0].ExternalID != "7001" {
		t.Fatalf("match = %+v, want source challonge / external 7001", matches)
	}
	if matches[0].A.UserID != ava.ID || matches[0].B.UserID != bo.ID || matches[0].ScoreA != 1 {
		t.Fatalf("match sides = %+v, want ava beat bo", matches[0])
	}
	// R10.2/R11.2 — the row keeps the bracket's stage and play order, and the
	// rebuild stamped the ±RP the history reads.
	if matches[0].Stage != domain.StageBracket || matches[0].PlayOrder != 150 {
		t.Errorf("stage/play order = %q/%d, want bracket/150", matches[0].Stage, matches[0].PlayOrder)
	}
	if !matches[0].PlayedAt.Equal(playedAt) {
		t.Errorf("played at = %v, want %v", matches[0].PlayedAt, playedAt)
	}
	if matches[0].ARPDelta == nil || *matches[0].ARPDelta != 12 || matches[0].BRPDelta == nil || *matches[0].BRPDelta != -12 {
		t.Errorf("±RP = %v / %v, want +12 / -12", matches[0].ARPDelta, matches[0].BRPDelta)
	}
}

// R10.4 — a scoreless 0–0 match is not a game: it is a no-show (someone left
// early or never came), even though Challonge keeps a winner_id so its bracket
// can advance. The sync counts it as a draw, records no match and moves no RP.
func TestSyncLeavesScorelessMatchUnrated(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	bo := link(t, st, ev, "bo", "22")
	row := complete("7001", bracket.WinnerPlayer1, side("11", "ava"), side("22", "bo"))
	row.Scores = "0 - 0" // Challonge still names player 1 as the winner
	row.Stage = domain.StageGroup
	row.PlayOrder = 4
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches:    []bracket.MatchRow{row},
	}

	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Applied != 0 || stats.Skipped != 0 || stats.Draws != 1 || stats.Removed != 0 {
		t.Fatalf("stats = %+v, want 0 applied, 0 skipped, 1 draw", stats)
	}
	matches, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("matches = %+v, want nothing recorded for a scoreless no-show", matches)
	}
	for _, u := range []domain.User{ava, bo} {
		if _, err := st.GetPlayerRating(context.Background(), ev.SeasonID, u.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s rating = %v, want ErrNotFound (a no-show rated nobody)", u.Username, err)
		}
	}
}

// R10.4 — a played match against an early leaver still counts. Only the
// scoreless result is ignored; a 4–2 result against a guest is a real game and
// moves the linked player — though under R8.7 its two-round margin scales the
// swing to 0.75 × +12 = +9.
func TestSyncCountsPlayedMatchAgainstEarlyLeaver(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	row := complete("7001", bracket.WinnerPlayer1, side("11", "ava"), side("999", "Walkin"))
	row.Scores = "4 - 2"
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches:    []bracket.MatchRow{row},
	}

	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Applied != 1 || stats.Draws != 0 || stats.Skipped != 0 {
		t.Fatalf("stats = %+v, want the played match rated", stats)
	}
	if got := ratingOf(t, st, ev.SeasonID, ava.ID); got.Rating != 1209 || got.Wins != 1 {
		t.Fatalf("ava = %+v, want 1209 W1 (a 4–2 is worth 0.75 of full K)", got)
	}
}

// R8.7/D70 — the bracket's score string is stored as the game's point margin,
// and the rebuild uses it: a 4–3 win between equals moves less than a 4–0.
func TestSyncStoresPointMargin(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	link(t, st, ev, "bo", "22")
	row := complete("7001", bracket.WinnerPlayer1, side("11", "ava"), side("22", "bo"))
	row.Scores = "4 - 3"
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches:    []bracket.MatchRow{row},
	}

	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Applied != 1 {
		t.Fatalf("stats = %+v, want the match rated", stats)
	}
	matches, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(matches) != 1 || matches[0].APoints != 4 || matches[0].BPoints != 3 {
		t.Fatalf("matches = %+v, want the 4–3 score stored as A 4 / B 3", matches)
	}
	// Equal players, coefficient 0.625: 1200 + 0.625×12 = 1207.5, shown as 1208.
	if got := ratingOf(t, st, ev.SeasonID, ava.ID); got.Rating != 1207.5 || got.Games != 1 {
		t.Fatalf("ava = %+v, want 1207.5 after one 4–3 win", got)
	}
}

// AC-R10.1 — a bracket with an unfinished match is refused before anything is
// recorded: a half-played event can never move the board.
func TestSyncRefusesUnfinishedBracket(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	bo := link(t, st, ev, "bo", "22")
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches: []bracket.MatchRow{
			complete("7001", bracket.WinnerPlayer1, side("11", "ava"), side("22", "bo")),
			{ID: "7002", State: "open", Player1: side("11", "ava"), Player2: side("22", "bo")},
		},
	}

	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if !errors.Is(err, domain.ErrBracketUnfinished) {
		t.Fatalf("err = %v, want ErrBracketUnfinished", err)
	}
	if stats.Applied != 0 || stats.AlreadyRated != 0 {
		t.Fatalf("stats = %+v, want nothing recorded", stats)
	}
	matches, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("matches = %+v, want none — the finished match must not sneak in", matches)
	}
	for _, u := range []domain.User{ava, bo} {
		if _, err := st.GetPlayerRating(context.Background(), ev.SeasonID, u.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s rating = %v, want ErrNotFound", u.Username, err)
		}
	}

	// Once that match completes, the same sync records the whole bracket.
	src.view.Matches[1].State = bracket.MatchComplete
	src.view.Matches[1].Winner = bracket.WinnerPlayer2
	stats, err = svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync after the bracket finished: %v", err)
	}
	if stats.Applied != 2 || stats.Completed != 2 {
		t.Fatalf("stats = %+v, want both matches recorded", stats)
	}
}

// AC-R10.2 — an unlinked participant is a guest (D34): anchored at 1200, never
// given a rating row, while the linked opponent still moves. Also proves the
// winner's side decides the score, whichever side carries the account.
func TestSyncGuestOpponent(t *testing.T) {
	svc, st, ev, src := newSync(t)
	bo := link(t, st, ev, "bo", "22")
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		// The guest (no registration) wins from side 1.
		Matches: []bracket.MatchRow{complete("7001", bracket.WinnerPlayer1, side("999", "Walkin"), side("22", "bo"))},
	}

	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Applied != 1 || stats.Players != 1 {
		t.Fatalf("stats = %+v, want 1 applied, 1 player", stats)
	}
	if len(stats.Guests) != 1 || stats.Guests[0] != "Walkin" {
		t.Fatalf("guests = %v, want [Walkin]", stats.Guests)
	}
	// bo lost to a 1200 guest on their first game → 1200 − 12.
	if got := ratingOf(t, st, ev.SeasonID, bo.ID); got.Rating != 1188 || got.Losses != 1 {
		t.Fatalf("bo = %+v, want 1188 L1", got)
	}
	// The guest never gets a rating row.
	if _, err := st.GetPlayerRating(context.Background(), ev.SeasonID, "999"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("guest rating = %v, want ErrNotFound", err)
	}
}

// AC-R10.3 — a repeated sync is a no-op: matches already recorded are reported
// as such and ratings stay at a single game's worth.
func TestSyncIsIdempotent(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	bo := link(t, st, ev, "bo", "22")
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches:    []bracket.MatchRow{complete("7001", bracket.WinnerPlayer2, side("11", "ava"), side("22", "bo"))},
	}
	if _, err := svc.SyncEventResults(context.Background(), ev.ID); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// The bracket is still the source of truth for where a match sits: a
	// re-sync refreshes the stage and play order on a row recorded before they
	// were stored, without counting the result twice (D57).
	src.view.Matches[0].Stage = domain.StageBracket
	src.view.Matches[0].PlayOrder = 150
	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if stats.Applied != 0 || stats.AlreadyRated != 1 {
		t.Fatalf("stats = %+v, want 0 applied / 1 already rated", stats)
	}
	matches, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(matches) != 1 || matches[0].Stage != domain.StageBracket || matches[0].PlayOrder != 150 {
		t.Fatalf("match after re-sync = %+v, want stage bracket / play 150", matches)
	}
	// R10.5 — the rebuild runs again and reproduces the board exactly, so it
	// reports no movement rather than pretending everyone played.
	if stats.Players != 0 {
		t.Fatalf("players = %d, want 0 (a re-run moves nobody)", stats.Players)
	}
	if got := ratingOf(t, st, ev.SeasonID, ava.ID); got.Rating != 1188 || got.Games != 1 {
		t.Fatalf("ava = %+v, want a single game's worth (1188, 1)", got)
	}
	if got := ratingOf(t, st, ev.SeasonID, bo.ID); got.Rating != 1212 {
		t.Fatalf("bo = %+v, want 1212", got)
	}
}

// R10.4 — a scoreless match an older rule had rated does not linger. The
// re-sync deletes the recorded row, and the rebuild that follows drops its RP
// from the board — the sync button is the repair as well as the first pass.
func TestResyncRemovesAScorelessMatch(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	bo := link(t, st, ev, "bo", "22")
	row := complete("7001", bracket.WinnerPlayer2, side("11", "ava"), side("22", "bo"))
	row.Scores = "4 - 2"
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches:    []bracket.MatchRow{row},
	}
	if _, err := svc.SyncEventResults(context.Background(), ev.ID); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if got := ratingOf(t, st, ev.SeasonID, bo.ID); got.Wins != 1 {
		t.Fatalf("bo before the correction = %+v, want the win", got)
	}

	// The bracket now says the game was scoreless — a no-show, not a result.
	src.view.Matches[0].Scores = "0 - 0"
	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if stats.Applied != 0 || stats.AlreadyRated != 0 || stats.Draws != 1 || stats.Removed != 1 {
		t.Fatalf("stats = %+v, want 1 draw, 1 removed, nothing applied", stats)
	}
	matches, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("matches = %+v, want the rated 0–0 row gone", matches)
	}
	for _, u := range []domain.User{ava, bo} {
		if _, err := st.GetPlayerRating(context.Background(), ev.SeasonID, u.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s rating = %v, want ErrNotFound after the only match was removed", u.Username, err)
		}
	}
}

// AC-R10.4 — matches that cannot move RP are skipped, not recorded: a bye, a
// finished match with no winner, and two guests.
func TestSyncSkipsUnusableMatches(t *testing.T) {
	svc, st, ev, src := newSync(t)
	ava := link(t, st, ev, "ava", "11")
	bo := link(t, st, ev, "bo", "22")
	src.view = bracket.EventMatchesView{
		BracketURL: "https://challonge.com/abc",
		Matches: []bracket.MatchRow{
			complete("2", bracket.WinnerPlayer1, side("11", "ava"), nil),                        // bye
			complete("3", "", side("11", "ava"), side("22", "bo")),                              // no winner
			complete("4", bracket.WinnerPlayer1, side("999", "Walkin"), side("998", "Drop-in")), // guest v guest
		},
	}
	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Matches != 3 || stats.Completed != 3 {
		t.Fatalf("stats = %+v, want 3 matches / 3 completed", stats)
	}
	if stats.Applied != 0 || stats.AlreadyRated != 0 || stats.Skipped != 3 || stats.Players != 0 {
		t.Fatalf("stats = %+v, want 0 applied, 3 skipped, 0 players", stats)
	}
	if len(stats.Guests) != 2 { // only the guest-v-guest match reached resolution
		t.Fatalf("guests = %v, want 2", stats.Guests)
	}
	if ms, err := st.ListMatchesBySeason(context.Background(), ev.SeasonID); err != nil || len(ms) != 0 {
		t.Fatalf("matches = %+v (err %v), want none recorded", ms, err)
	}
	if _, err := st.GetPlayerRating(context.Background(), ev.SeasonID, ava.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ava rating = %v, want ErrNotFound (nothing was rated)", err)
	}
	if _, err := st.GetPlayerRating(context.Background(), ev.SeasonID, bo.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("bo rating = %v, want ErrNotFound (nothing was rated)", err)
	}
}

// An event with no bracket yet is not an error — there is simply nothing to do.
func TestSyncWithoutBracket(t *testing.T) {
	svc, _, ev, _ := newSync(t)
	stats, err := svc.SyncEventResults(context.Background(), ev.ID)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if stats.Matches != 0 || stats.Applied != 0 || stats.BracketURL != "" {
		t.Fatalf("stats = %+v, want an empty summary", stats)
	}
}

// A Challonge failure is reported, not swallowed.
func TestSyncPropagatesBracketFailure(t *testing.T) {
	svc, _, ev, src := newSync(t)
	src.err = domain.ErrChallonge
	if _, err := svc.SyncEventResults(context.Background(), ev.ID); !errors.Is(err, domain.ErrChallonge) {
		t.Fatalf("err = %v, want ErrChallonge", err)
	}
}

// D81 — the bracket is credited to the event's own season, which may differ
// from the season the admin pinned as the public default (D77). The default is
// never consulted by the sync.
func TestD81_SyncCreditsTheEventsSeasonNotTheDefault(t *testing.T) {
	ctx := context.Background()
	svc, st, ev, src := newSync(t)

	// A second, newer season is pinned as the public default.
	other, err := st.CreateSeason(ctx, domain.Season{
		ID: id.New(), Name: "S2",
		StartsAt: time.Now(), EndsAt: time.Now().Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("seed other season: %v", err)
	}
	if err := st.SetDefaultSeasonID(ctx, other.ID); err != nil {
		t.Fatalf("pin default season: %v", err)
	}

	ava := link(t, st, ev, "ava", "p1")
	bo := link(t, st, ev, "bo", "p2")
	src.view = bracket.EventMatchesView{Matches: []bracket.MatchRow{
		complete("m1", bracket.WinnerPlayer1, side("p1", "ava"), side("p2", "bo")),
	}}

	if _, err := svc.SyncEventResults(ctx, ev.ID); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := ratingOf(t, st, ev.SeasonID, ava.ID); got.Games != 1 {
		t.Fatalf("event season rating games = %d, want 1", got.Games)
	}
	if got := ratingOf(t, st, ev.SeasonID, bo.ID); got.Games != 1 {
		t.Fatalf("event season rating games = %d, want 1", got.Games)
	}
	if _, err := st.GetPlayerRating(ctx, other.ID, ava.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("default season should be untouched, got err %v", err)
	}
}
