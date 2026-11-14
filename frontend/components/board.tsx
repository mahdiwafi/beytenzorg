"use client";

// The public board (D20/D63) — the site's front door, and the only page a
// visitor without an account can read in full.
//
// Layout: the top three stand on a podium, the rest of the ranks follow under
// their band heading (Top 20% / Top 60% / Participant, by RP percentile). The
// board has two modes (D74): **Everyone** ranks calibrated and provisional
// players together, marking the provisional rows so they can see their
// placement; **Ranked only** is the official board, calibrated players alone.
// Players under five games have no visible RP, so they stay in an unranked
// Calibrating list below the Everyone view. The visitor's own line is pinned to
// the bottom once they are signed in. The rows carry rank, avatar, name, record
// with win % and RP; ranks 1–10 are emphasised wherever they appear.

import { useEffect, useRef, useState, type CSSProperties } from "react";
import Link from "next/link";
import { Avatar } from "@/components/avatar";
import {
  CalibratingPlayer,
  Leaderboard,
  LeaderboardPlayer,
  Season,
  leaderboard,
  listSeasons,
} from "@/lib/api";
import { localeTag, useT, type Translate } from "@/lib/i18n";
import { useSession } from "@/lib/session";

const MEDALS = ["gold", "silver", "bronze"] as const;

type Mode = "everyone" | "ranked";

export function Board({ board: defaultBoard }: { board: Leaderboard | null }) {
  const { token, account, ready } = useSession();
  const { locale, t } = useT();
  const [mode, setMode] = useState<Mode>("everyone");
  // D76/D77 — the server renders the season the public board defaults to (the
  // admin's pin, or the date-based current season). The dropdown is signed-in
  // chrome: a visitor with an account may ask for another season, and the API
  // refuses that request without a token.
  const [seasons, setSeasons] = useState<Season[]>([]);
  const [selected, setSelected] = useState(""); // "" = the default season
  const [chosen, setChosen] = useState<Leaderboard | null>(null);
  const [switching, setSwitching] = useState(false);
  const [seasonError, setSeasonError] = useState("");
  const requestSeq = useRef(0);

  useEffect(() => {
    if (!token) return;
    let live = true;
    listSeasons(token)
      .then((res) => {
        if (live) setSeasons(res.seasons);
      })
      .catch(() => {
        /* the picker is chrome; the default board still works without it */
      });
    return () => {
      live = false;
    };
  }, [token]);

  function chooseSeason(id: string) {
    setSelected(id);
    setSeasonError("");
    if (!id || !token) return;
    // A quick second choice must not be overwritten by the first response.
    const seq = ++requestSeq.current;
    setSwitching(true);
    leaderboard(id, token)
      .then((next) => {
        if (seq === requestSeq.current) setChosen(next);
      })
      .catch(() => {
        if (seq !== requestSeq.current) return;
        setSelected("");
        setSeasonError(t("Could not load that season."));
      })
      .finally(() => {
        if (seq === requestSeq.current) setSwitching(false);
      });
  }

  // Signing out drops any chosen season: the public board is the default one.
  const board = token && selected && chosen ? chosen : defaultBoard;

  if (!board) {
    return (
      <div className="board-wrap">
        <NoBoard />
      </div>
    );
  }

  // Older API responses do not carry the two views; treat them as "the official
  // bands are the only view" rather than crashing the board.
  const everyone = board.everyone ?? {
    players: board.players,
    bands: board.bands,
    calibrating: [],
  };
  const shownBands = mode === "everyone" ? everyone.bands : board.bands;
  const players = shownBands.flatMap((b) => b.players);
  const calibrating = mode === "everyone" ? everyone.calibrating : [];
  const provisionalCount = Math.max(0, everyone.players - board.players);
  const hiddenCount = everyone.calibrating.length;

  const official = account
    ? board.bands.flatMap((b) => b.players).find((p) => p.user_id === account.id)
    : undefined;
  const preview = account
    ? everyone.bands.flatMap((b) => b.players).find((p) => p.user_id === account.id)
    : undefined;
  const hidden = account
    ? everyone.calibrating.find((p) => p.user_id === account.id)
    : undefined;
  const mine = pickPinned(mode, official, preview, hidden, t);

  const nothingYet = everyone.players === 0 && hiddenCount === 0;
  // Newest first; the default season is already what the empty value shows.
  const seasonOptions = [...seasons].sort((a, b) => b.starts_at.localeCompare(a.starts_at));

  return (
    <div className="board-wrap">
      <header className="board-head rise">
        <div>
          <p className="eyebrow">
            <span className="pulse" />
            {board.season?.name ? board.season.name : t("Season")}
          </p>
          <h1>{t("Leaderboard")}</h1>
          <p className="board-sub">
            <b>{t("Rank Points")}</b> · {t("resets each season")} ·{" "}
            <Link className="link" href="/how-to#ratings">
              {t("How are ratings counted?")}
            </Link>
          </p>
          <div className="board-controls">
            <div className="board-modes" role="group" aria-label={t("Leaderboard view")}>
              <button
                type="button"
                className={mode === "everyone" ? "board-mode is-on" : "board-mode"}
                aria-pressed={mode === "everyone"}
                onClick={() => setMode("everyone")}
              >
                {t("Everyone")}
              </button>
              <button
                type="button"
                className={mode === "ranked" ? "board-mode is-on" : "board-mode"}
                aria-pressed={mode === "ranked"}
                onClick={() => setMode("ranked")}
              >
                {t("Ranked only")}
              </button>
            </div>
            {ready && token && seasonOptions.length > 0 && (
              <label className="board-season">
                <span>{t("Season")}</span>
                <select
                  value={selected}
                  onChange={(e) => chooseSeason(e.target.value)}
                  disabled={switching}
                >
                  <option value="">
                    {t("Default")}
                    {defaultBoard?.season?.name ? ` — ${defaultBoard.season.name}` : ""}
                  </option>
                  {seasonOptions.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {seasonError && <span className="board-season-error">{seasonError}</span>}
          </div>
          <p className="board-mode-note">
            {mode === "everyone"
              ? provisionalCount > 0
                ? t(
                    provisionalCount === 1
                      ? "{n} provisional player marked. Placements are a preview; the official board is one tap away."
                      : "{n} provisional players marked. Placements are a preview; the official board is one tap away.",
                    { n: provisionalCount },
                  )
                : t("Placements include provisional players, marked as such.")
              : provisionalCount > 0
                ? t("Official board — calibrated players only. {n} still calibrating.", {
                    n: provisionalCount,
                  })
                : t("Official board — calibrated players only.")}
          </p>
        </div>
        <div className="board-count">
          <b>{mode === "everyone" ? everyone.players : board.players}</b>
          <span>{t(mode === "everyone" ? "players shown" : "ranked players")}</span>
        </div>
      </header>

      {nothingYet ? (
        <div className="empty" style={{ marginTop: 22 }}>
          {t("Nobody has played a rated match yet this season. Rank Points appear after 5 rated matches, and a player joins the ranks at 15.")}
        </div>
      ) : players.length === 0 && calibrating.length === 0 ? (
        <div className="empty" style={{ marginTop: 22 }}>
          {t("No ranked players yet.")}{" "}
          {provisionalCount > 0
            ? t("{n} still calibrating — switch to Everyone to see where they place.", {
                n: provisionalCount,
              })
            : t("Players appear here once they reach 15 rated matches.")}
        </div>
      ) : (
        <>
          {players.length >= 3 && <Podium top={players.slice(0, 3)} />}

          {shownBands.map((band, i) => {
            // The podium already shows ranks 1–3, so the list picks up after
            // them; a band with nothing left to show gets no heading at all.
            // With fewer than three ranked players there is no podium, so every
            // row stays in the list.
            const rows =
              players.length >= 3 ? band.players.filter((p) => p.rank > 3) : band.players;
            if (rows.length === 0) return null;
            return (
              <section key={band.label}>
                <div className="lb-head rise" style={delay(140 + i * 60)}>
                  <span>
                    {t(band.label)} · {bandCount(rows.length, band.players.length, t)}
                  </span>
                  {band.awarded && <span className="chip chip--lime">{t("Awarded")}</span>}
                </div>
                <ol className="lb-list">
                  {rows.map((p, j) => (
                    <BoardRow key={p.user_id} player={p} delay={180 + i * 60 + j * 40} />
                  ))}
                </ol>
              </section>
            );
          })}

          {calibrating.length > 0 && (
            <section>
              <div className="lb-head rise" style={delay(140 + shownBands.length * 60)}>
                <span>{t("Calibrating · {n} players", { n: calibrating.length })}</span>
                <span className="chip chip--warn">{t("Unranked")}</span>
              </div>
              <ol className="lb-list">
                {calibrating.map((p, j) => (
                  <CalibratingRow
                    key={p.user_id}
                    player={p}
                    delay={180 + shownBands.length * 60 + j * 40}
                  />
                ))}
              </ol>
            </section>
          )}
        </>
      )}

      {ready && token && account && (
        <div className="lb-you">
          <div className="lb-you__inner">
            {mine ? (
              <>
                <span className="lb-rank">{mine.rank ?? "—"}</span>
                <Avatar name={mine.username} src={mine.avatar_url} size={36} />
                <span className="lb-name">
                  <Link href="/me">
                    <b>
                      {mine.username} <span className="you-tag">{t("You")}</span>
                    </b>
                  </Link>
                  <em>{mine.note}</em>
                </span>
                <span className={mine.rating === null ? "lb-pts is-muted" : "lb-pts"}>
                  {mine.rating === null ? "—" : mine.rating.toLocaleString(localeTag(locale))}
                </span>
              </>
            ) : (
              <>
                <span />
                <Avatar name={account.username} size={36} />
                <span className="lb-name">
                  <b>{account.username}</b>
                  <em>
                    {selected
                      ? t("Not on the board in this season")
                      : t("Not on the board yet — RP appears after 5 rated matches")}
                  </em>
                </span>
                <Link className="link" href="/me">
                  {t("My profile →")}
                </Link>
              </>
            )}
          </div>
        </div>
      )}

      {ready && !token && (
        <div className="lb-you">
          <div className="lb-you__inner">
            <span />
            <span />
            <span className="lb-name">
              <b>{t("Your name here?")}</b>
              <em>{t("An account keeps your Rank Points, your deck and your match history")}</em>
            </span>
            <Link className="btn btn--primary btn--sm" href="/register">
              {t("Join")}
            </Link>
          </div>
        </div>
      )}
    </div>
  );
}

function NoBoard() {
  const { t } = useT();
  return (
    <>
      <header className="board-head">
        <div>
          <p className="eyebrow">
            <span className="pulse" /> Beytenzorg
          </p>
          <h1>{t("Leaderboard")}</h1>
          <p className="board-sub">
            <b>{t("Rank Points")}</b> · {t("resets each season")}
          </p>
        </div>
      </header>
      <div className="empty" style={{ marginTop: 22 }}>
        {t("The board opens with the first season — no season has been created yet, or the standings could not be loaded. Reload in a moment.")}
      </div>
    </>
  );
}

function Podium({ top }: { top: LeaderboardPlayer[] }) {
  const { t } = useT();
  const [first, second, third] = top;
  // The champion stands in the middle, so the grid order is 2 · 1 · 3.
  return (
    <section className="podium" aria-label={t("Top three players")}>
      <div className="slot slot--2 rise" style={delay(120)}>
        <Slot player={second} place={2} />
      </div>
      <div className="slot slot--1 rise" style={delay(60)}>
        <Crown />
        <Slot player={first} place={1} />
      </div>
      <div className="slot slot--3 rise" style={delay(180)}>
        <Slot player={third} place={3} />
      </div>
    </section>
  );
}

function Slot({ player, place }: { player: LeaderboardPlayer; place: 1 | 2 | 3 }) {
  const { locale, t } = useT();
  return (
    <>
      <Avatar
        name={player.username}
        src={player.avatar_url}
        size={place === 1 ? 82 : 64}
        ring={MEDALS[place - 1]}
        medal={place}
      />
      <Link className="pname" href={`/players/${player.user_id}`}>
        {player.username}
      </Link>
      <div className="ptag">
        {t(place === 1 ? "Champion" : place === 2 ? "2nd place" : "3rd place")}
        {player.provisional && <span className="ptag__prov">{t("Provisional")}</span>}
      </div>
      <div className="prec">{record(player)}</div>
      <div className="ppts">{player.rating.toLocaleString(localeTag(locale))}</div>
      <div className={`pedestal pedestal--${place}`}>
        <b>{place}</b>
      </div>
    </>
  );
}

function Crown() {
  return (
    <svg className="crown" viewBox="0 0 24 24" aria-hidden="true">
      <path
        d="M3 7.5l4 3.2L12 4l5 6.7 4-3.2-1.7 11H4.7L3 7.5z"
        fill="url(#crown-grad)"
        stroke="rgba(169,126,18,.7)"
        strokeWidth="0.8"
        strokeLinejoin="round"
      />
      <circle cx="12" cy="17.4" r="1.1" fill="#fff8dd" opacity="0.8" />
      <defs>
        <linearGradient id="crown-grad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#fff6d0" />
          <stop offset="1" stopColor="#e8b62b" />
        </linearGradient>
      </defs>
    </svg>
  );
}

// A row is the way into a profile (R9.3): the whole line is the link, so the
// tap target is the row and not the username in it.
function BoardRow({ player, delay: after }: { player: LeaderboardPlayer; delay: number }) {
  const { locale, t } = useT();
  return (
    <li>
      <Link
        className={player.top10 ? "lb-row is-top rise" : "lb-row rise"}
        style={delay(after)}
        href={`/players/${player.user_id}`}
      >
        <span className="lb-rank">{player.rank}</span>
        <Avatar name={player.username} src={player.avatar_url} size={36} />
        <span className="lb-name">
          <b>{player.username}</b>
          <em>
            {player.provisional && <span className="lb-prov">{t("Provisional")}</span>}
            {record(player)}
          </em>
        </span>
        <span className="lb-pts">{player.rating.toLocaleString(localeTag(locale))}</span>
      </Link>
    </li>
  );
}

// An unranked row in the Everyone view: under five games, so there is no RP to
// place. The dash says there is no rank, and the right column counts down to
// the number (D72/D74).
function CalibratingRow({
  player,
  delay: after,
}: {
  player: CalibratingPlayer;
  delay: number;
}) {
  const { locale, t } = useT();
  return (
    <li>
      <Link
        className="lb-row rise"
        style={delay(after)}
        href={`/players/${player.user_id}`}
      >
        <span className="lb-rank">—</span>
        <Avatar name={player.username} src={player.avatar_url} size={36} />
        <span className="lb-name">
          <b>{player.username}</b>
          <em>{record(player)}</em>
        </span>
        <span className={player.rating === null ? "lb-pts is-muted" : "lb-pts"}>
          {player.rating === null ? (
            <small>{t("{n} to RP", { n: player.games_to_rating })}</small>
          ) : (
            player.rating.toLocaleString(localeTag(locale))
          )}
        </span>
      </Link>
    </li>
  );
}

type Pinned = {
  username: string;
  avatar_url: string;
  rating: number | null;
  rank: number | null;
  note: string;
};

// The pinned line follows the selected view (D74): Ranked only shows the
// official rank; Everyone shows the combined placement. A provisional player in
// Ranked mode still sees their RP and the games needed to be ranked, and a
// still-hidden player sees the countdown instead.
function pickPinned(
  mode: Mode,
  official: LeaderboardPlayer | undefined,
  preview: LeaderboardPlayer | undefined,
  hidden: CalibratingPlayer | undefined,
  t: Translate,
): Pinned | undefined {
  if (mode === "ranked" && official) {
    return {
      username: official.username,
      avatar_url: official.avatar_url,
      rating: official.rating,
      rank: official.rank,
      note: record(official),
    };
  }
  if (preview) {
    if (!preview.provisional) {
      return {
        username: preview.username,
        avatar_url: preview.avatar_url,
        rating: preview.rating,
        rank: preview.rank,
        note: record(preview),
      };
    }
    return {
      username: preview.username,
      avatar_url: preview.avatar_url,
      rating: preview.rating,
      rank: mode === "everyone" ? preview.rank : null,
      note:
        mode === "everyone"
          ? `${record(preview)} · ${t("Provisional")}`
          : `${record(preview)} · ${t("Provisional")} · ${t("{n} to ranked", {
              n: preview.games_needed,
            })}`,
    };
  }
  if (hidden) {
    return {
      username: hidden.username,
      avatar_url: hidden.avatar_url,
      rating: null,
      rank: null,
      note: `${record(hidden)} · ${t("{n} matches to RP", { n: hidden.games_to_rating })}`,
    };
  }
  return undefined;
}

// The staggered entrance: one CSS animation, offset per element.
function delay(ms: number): CSSProperties {
  return { "--d": `${ms}ms` } as CSSProperties;
}

// "12–3 · 80%" — the record is what players compare; the win rate is what the
// spec puts on the row (R9.3).
function record(p: { wins: number; losses: number; draws: number }): string {
  const decided = p.wins + p.losses + p.draws;
  const pct = decided > 0 ? Math.round((p.wins / decided) * 100) : 0;
  const draws = p.draws > 0 ? `–${p.draws}` : "";
  return `${p.wins}–${p.losses}${draws} · ${pct}%`;
}

// The podium eats the first three ranks, so a band's heading counts what the
// list below it actually shows.
function bandCount(shown: number, total: number, t: Translate): string {
  return shown === total
    ? t("{n} players", { n: total })
    : t("{shown} of {total} players", { shown, total });
}
