"use client";

// The public board (D20/D63) — the site's front door, and the only page a
// visitor without an account can read in full.
//
// Layout: the top three stand on a podium, the rest of the ranks follow under
// their band heading (Top 20% / Top 60% / Participant, by RP percentile), then
// the players who are not ranked yet appear unranked under "Calibrating" — the
// board shows the whole field, never only the calibrated part of it (D72). The
// visitor's own line is pinned to the bottom once they are signed in. The rows
// carry rank, avatar, name, record with win % and RP; ranks 1–10 are emphasised
// wherever they appear.

import type { CSSProperties } from "react";
import Link from "next/link";
import { Avatar } from "@/components/avatar";
import { CalibratingPlayer, Leaderboard, LeaderboardPlayer } from "@/lib/api";
import { useSession } from "@/lib/session";

const MEDALS = ["gold", "silver", "bronze"] as const;

export function Board({ board }: { board: Leaderboard | null }) {
  const { token, account, ready } = useSession();

  if (!board) {
    return (
      <div className="board-wrap">
        <NoBoard />
      </div>
    );
  }

  const players = board.bands.flatMap((b) => b.players);
  // Older API responses do not carry the list; treat that as "nobody waiting"
  // rather than crashing the board.
  const calibrating = board.calibrating ?? [];
  const mineRanked = account ? players.find((p) => p.user_id === account.id) : undefined;
  const mineCalibrating = account
    ? calibrating.find((p) => p.user_id === account.id)
    : undefined;
  const mine = mineRanked ?? mineCalibrating;

  return (
    <div className="board-wrap">
      <header className="board-head rise">
        <div>
          <p className="eyebrow">
            <span className="pulse" />
            {board.season?.name ? board.season.name : "Season"}
          </p>
          <h1>Leaderboard</h1>
          <p className="board-sub">
            <b>Rank Points</b> · resets each season
          </p>
        </div>
        <div className="board-count">
          <b>{board.players}</b>
          <span>ranked players</span>
        </div>
      </header>

      {players.length === 0 && calibrating.length === 0 ? (
        <div className="empty" style={{ marginTop: 22 }}>
          Nobody has played a rated match yet this season. Rank Points appear after 5
          rated matches, and a player joins the ranks at 15.
        </div>
      ) : (
        <>
          {players.length >= 3 && <Podium top={players.slice(0, 3)} />}

          {board.bands.map((band, i) => {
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
                    {band.label} · {bandCount(rows.length, band.players.length)}
                  </span>
                  {band.awarded && <span className="chip chip--lime">Awarded</span>}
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
              <div className="lb-head rise" style={delay(140 + board.bands.length * 60)}>
                <span>Calibrating · {calibrating.length} players</span>
                <span className="chip chip--warn">Unranked</span>
              </div>
              <ol className="lb-list">
                {calibrating.map((p, j) => (
                  <CalibratingRow
                    key={p.user_id}
                    player={p}
                    delay={180 + board.bands.length * 60 + j * 40}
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
                <span className="lb-rank">{mineRanked ? mineRanked.rank : "—"}</span>
                <Avatar name={mine.username} src={mine.avatar_url} size={36} />
                <span className="lb-name">
                  <Link href="/me">
                    <b>
                      {mine.username} <span className="you-tag">You</span>
                    </b>
                  </Link>
                  <em>{mineNote(mineRanked, mineCalibrating)}</em>
                </span>
                <span className={mine.rating === null ? "lb-pts is-muted" : "lb-pts"}>
                  {mine.rating === null ? "—" : mine.rating.toLocaleString()}
                </span>
              </>
            ) : (
              <>
                <span />
                <Avatar name={account.username} size={36} />
                <span className="lb-name">
                  <b>{account.username}</b>
                  <em>Not on the board yet — RP appears after 5 rated matches</em>
                </span>
                <Link className="link" href="/me">
                  My profile →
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
              <b>Your name here?</b>
              <em>An account keeps your Rank Points, your deck and your match history</em>
            </span>
            <Link className="btn btn--primary btn--sm" href="/register">
              Join
            </Link>
          </div>
        </div>
      )}
    </div>
  );
}

function NoBoard() {
  return (
    <>
      <header className="board-head">
        <div>
          <p className="eyebrow">
            <span className="pulse" /> Beytenzorg
          </p>
          <h1>Leaderboard</h1>
          <p className="board-sub">
            <b>Rank Points</b> · resets each season
          </p>
        </div>
      </header>
      <div className="empty" style={{ marginTop: 22 }}>
        The board opens with the first season — no season has been created yet, or the
        standings could not be loaded. Reload in a moment.
      </div>
    </>
  );
}

function Podium({ top }: { top: LeaderboardPlayer[] }) {
  const [first, second, third] = top;
  // The champion stands in the middle, so the grid order is 2 · 1 · 3.
  return (
    <section className="podium" aria-label="Top three players">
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
      <div className="ptag">{place === 1 ? "Champion" : `${place}${place === 2 ? "nd" : "rd"} place`}</div>
      <div className="ppts">{player.rating.toLocaleString()}</div>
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
          <em>{record(player)}</em>
        </span>
        <span className="lb-pts">{player.rating.toLocaleString()}</span>
      </Link>
    </li>
  );
}

// A not-yet-ranked row (D72). There is no rank number — the dash says so — and
// the right column shows the RP only once it is visible to the player (five
// games). Until then it shows the countdown, so the board explains itself.
function CalibratingRow({
  player,
  delay: after,
}: {
  player: CalibratingPlayer;
  delay: number;
}) {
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
            <small>{player.games_to_rating} to RP</small>
          ) : (
            <>
              {player.rating.toLocaleString()}
              <small>Provisional</small>
            </>
          )}
        </span>
      </Link>
    </li>
  );
}

// The pinned line's second row: ranked players show their record; a
// provisional player is marked as such; a still-hidden player sees the
// countdown instead (D72).
function mineNote(
  ranked: LeaderboardPlayer | undefined,
  calibrating: CalibratingPlayer | undefined,
): string {
  if (ranked) return record(ranked);
  if (!calibrating) return "";
  if (calibrating.provisional) return `${record(calibrating)} · Provisional`;
  return `${record(calibrating)} · ${calibrating.games_to_rating} matches to RP`;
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
function bandCount(shown: number, total: number): string {
  return shown === total ? `${total} players` : `${shown} of ${total} players`;
}
