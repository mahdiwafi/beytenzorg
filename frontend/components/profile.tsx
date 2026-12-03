"use client";

// A player's identity card and the match history under it (R11) — one component
// for your own profile and for everybody else's, because the endpoints are one
// set (R11.1). The only difference is the actions: on your own card you can
// replace the avatar and step into the signed-in app.
//
// Every number here comes from the API ready-made: the RP, rank and band are the
// board's own (D64) and the ±RP is the stored replay value (R11.2). RP appears
// after five rated games; until fifteen the card tags it Provisional and holds
// back the rank and band (D72). Under five games the card says how many are
// still in front of them instead (R11.5).

import { useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties } from "react";
import Link from "next/link";
import { Avatar } from "@/components/avatar";
import { HistoryMatch, PlayerProfile as Card, playerMatches, playerProfile, uploadAvatar } from "@/lib/api";
import { CLUB_ZONE } from "@/lib/club-time";
import { localeTag, useT } from "@/lib/i18n";
import { failureMessage } from "@/lib/failure";
import { useSession } from "@/lib/session";

export type ProfileView = "full" | "history";

const MEDALS = ["gold", "silver", "bronze"] as const;

export function PlayerProfile({
  userId,
  own = false,
  view = "full",
}: {
  userId: string;
  own?: boolean;
  view?: ProfileView;
}) {
  const { token } = useSession();
  const { t } = useT();
  const [card, setCard] = useState<Card | null>(null);
  const [matches, setMatches] = useState<HistoryMatch[] | null>(null);
  const [error, setError] = useState("");
  const [version, setVersion] = useState(0); // bumped to re-fetch after an upload

  useEffect(() => {
    if (!token || !userId) return;
    let alive = true;
    Promise.all([playerProfile(token, userId), playerMatches(token, userId)]).then(
      ([p, h]) => {
        if (!alive) return;
        setCard(p.profile);
        setMatches(h.matches);
        setError("");
      },
      (err: unknown) => {
        if (!alive) return;
        setError(failureMessage(err, t, t("Could not load this profile.")));
      },
    );
    return () => {
      alive = false;
    };
  }, [token, userId, version, t]);

  if (error) {
    return (
      <div className="page-wrap">
        <p className="alert alert--err">{error}</p>
      </div>
    );
  }
  if (!card || !matches) {
    return (
      <div className="page-wrap">
        <p className="faint" style={{ padding: "40px 0" }}>
          {t("Loading…")}
        </p>
      </div>
    );
  }

  const avatar = card.avatar_url && version ? `${card.avatar_url}?v=${version}` : card.avatar_url;

  return (
    <div className="page-wrap">
      {view === "history" ? (
        <header className="board-head rise">
          <div>
            <p className="eyebrow">
              <span className="pulse" />
              {card.season.name}
            </p>
            <h1>{t("Match history")}</h1>
            <p className="board-sub">
              <Link className="link" href={`/players/${card.user_id}`}>
                {card.username}
              </Link>{" "}
              · {t(matches.length === 1 ? "{n} rated match" : "{n} rated matches", { n: matches.length })}
              {" · "}
              <Link className="link" href="/how-to#ratings">
                {t("How are ratings counted?")}
              </Link>
            </p>
          </div>
        </header>
      ) : (
        <Hero
          card={card}
          avatar={avatar}
          form={matches.slice(0, 5)}
          own={own}
          onUploaded={() => setVersion((v) => v + 1)}
        />
      )}

      {view === "full" && <Stats card={card} />}
      {view === "full" && <Trend card={card} matches={matches} />}

      <History matches={matches} card={card} full={view === "history"} own={own} />
    </div>
  );
}

function Hero({
  card,
  avatar,
  form,
  own,
  onUploaded,
}: {
  card: Card;
  avatar: string;
  form: HistoryMatch[];
  own: boolean;
  onUploaded: () => void;
}) {
  const file = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const { token } = useSession();
  const { t } = useT();

  async function pick(f: File | undefined) {
    if (!f || !token) return;
    setBusy(true);
    setErr("");
    try {
      await uploadAvatar(token, f);
      onUploaded();
    } catch (e) {
      setErr(failureMessage(e, t, t("Could not upload that image.")));
    } finally {
      setBusy(false);
    }
  }

  // The medal is the board's podium language, so only a top-three rank wears
  // one; anyone else gets the plain ring and their rank is in the meta line.
  const podium = card.rank != null && card.rank <= 3 ? MEDALS[card.rank - 1] : undefined;

  return (
    <section className="hero rise">
      <div className="hero__face">
        <Avatar
          name={card.username}
          src={avatar}
          size={84}
          ring={podium}
          medal={podium ? (card.rank ?? undefined) : undefined}
        />
        {own && (
          <>
            <button
              className="avatar-edit"
              type="button"
              onClick={() => file.current?.click()}
              disabled={busy}
            >
              {t(busy ? "Uploading…" : card.avatar_url ? "Replace" : "Add photo")}
            </button>
            <input
              ref={file}
              className="visually-hidden"
              type="file"
              accept="image/png,image/jpeg,image/gif,image/webp"
              onChange={(e) => pick(e.target.files?.[0])}
            />
          </>
        )}
      </div>

      <div className="hero__id">
        <h1 className="hero__name">
          {card.username}
          {card.calibrated ? (
            <span className="chip chip--lime">{card.band}</span>
          ) : card.provisional ? (
            <span className="chip chip--warn">{t("Provisional")}</span>
          ) : (
            <span className="chip">{t("Calibrating")}</span>
          )}
        </h1>
        <p className="hero__meta">
          <span className="chip chip--solid">{card.season.name}</span>
          {card.calibrated && card.rank ? <span>{t("Rank #{n}", { n: card.rank })}</span> : null}
          <span>
            {t(card.games === 1 ? "{n} rated match this season" : "{n} rated matches this season", {
              n: card.games,
            })}
          </span>
        </p>
        <Last5 matches={form} />
        {own && (
          <div className="row" style={{ gap: 14, marginTop: 2 }}>
            <Link className="link" href="/me/matches">
              {t("All matches →")}
            </Link>
            <Link className="link" href="/me/registrations">
              {t("My registrations →")}
            </Link>
            <Link className="link" href="/account">
              {t("Account settings →")}
            </Link>
          </div>
        )}
        {err && <p className="alert alert--err">{err}</p>}
      </div>

      <div className="hero__rp">
        {card.rating !== null ? (
          <>
            <b>{card.rating.toLocaleString()}</b>
            <span>
              {card.provisional
                ? `${t("Provisional")} · ${t(
                    card.games_needed === 1 ? "{n} match to be ranked" : "{n} matches to be ranked",
                    { n: card.games_needed },
                  )}`
                : t("Rank Points")}
            </span>
          </>
        ) : (
          <>
            <b className="is-muted">{t("Calibrating")}</b>
            <span>
              {t(card.games_to_rating === 1 ? "{n} match to go" : "{n} matches to go", {
                n: card.games_to_rating,
              })}
            </span>
          </>
        )}
      </div>
    </section>
  );
}

function Last5({ matches }: { matches: HistoryMatch[] }) {
  const { t } = useT();
  if (matches.length === 0) return null;
  const last = matches.slice(0, 5).reverse();
  return (
    <div className="row" style={{ gap: 10 }}>
      <span className="kicker">{t("Last {n}", { n: last.length })}</span>
      <span className="form5">
        {last.map((m) => (
          <i key={m.id} className={m.result === "win" ? "w" : m.result === "loss" ? "l" : "d"}>
            {m.result === "win" ? "W" : m.result === "loss" ? "L" : "D"}
          </i>
        ))}
      </span>
    </div>
  );
}

function Stats({ card }: { card: Card }) {
  const { t } = useT();
  const record = `${card.wins}–${card.losses}${card.draws > 0 ? `–${card.draws}` : ""}`;
  return (
    <section className="stat-grid rise" style={{ "--d": "80ms" } as CSSProperties}>
      <div className="stat stat--accent">
        <div className="stat__lbl">{t("Win rate")}</div>
        <div className="stat__num">{card.games > 0 ? `${card.win_percent}%` : "—"}</div>
        <div className="stat__sub">
          {t("{n} of {m} this season", { n: card.wins, m: card.games })}
        </div>
      </div>
      <div className="stat">
        <div className="stat__lbl">{t("Matches")}</div>
        <div className="stat__num">{card.games}</div>
        <div className="stat__sub">{t("played this season")}</div>
      </div>
      <div className="stat">
        <div className="stat__lbl">{t("Record")}</div>
        <div className="stat__num">{record}</div>
        <div className="stat__sub">
          {t("W–L")}
          {card.draws > 0 ? "–D" : ""} · {t("this season")}
        </div>
      </div>
      <div className="stat">
        <div className="stat__lbl">{t("Rank")}</div>
        <div className="stat__num">{card.calibrated && card.rank ? `#${card.rank}` : "—"}</div>
        <div className="stat__sub">
          {card.calibrated
            ? t(card.band)
            : card.provisional
              ? t("{n} more to be ranked", { n: card.games_needed })
              : t("{n} more for Rank Points", { n: card.games_to_rating })}
        </div>
      </div>
    </section>
  );
}

// Trend is the running RP the season's ±RP adds up to — the same numbers the
// history prints, so the line and the list can never disagree.
function Trend({ card, matches }: { card: Card; matches: HistoryMatch[] }) {
  const { t } = useT();
  const chart = useMemo(() => sparkline(matches), [matches]);
  if (!chart) return null;
  return (
    <section className="card rise" style={{ "--d": "140ms", marginTop: 16 } as CSSProperties}>
      <div className="between">
        <div>
          <div className="kicker">{t("Rank Points trend")}</div>
          <div className="muted" style={{ fontSize: 12.5 }}>
            {card.season.name} ·{" "}
            {t(chart.played === 1 ? "{change} over {n} rated match" : "{change} over {n} rated matches", {
              change: signed(chart.change),
              n: chart.played,
            })}{" "}
            · {t("graded newest first")}
          </div>
        </div>
      </div>
      <svg className="spark" viewBox="0 0 600 60" preserveAspectRatio="none" aria-hidden="true">
        <defs>
          <linearGradient id="spark-fill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stopColor="var(--brand)" stopOpacity="0.45" />
            <stop offset="1" stopColor="var(--brand)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path d={chart.area} fill="url(#spark-fill)" />
        <polyline
          points={chart.line}
          fill="none"
          stroke="var(--brand)"
          strokeWidth="2.5"
          strokeLinejoin="round"
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
        />
      </svg>
    </section>
  );
}

function History({
  matches,
  card,
  full,
  own,
}: {
  matches: HistoryMatch[];
  card: Card;
  full: boolean;
  own: boolean;
}) {
  const { locale, t } = useT();
  const tag = localeTag(locale);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<"all" | "win" | "loss">("all");

  const shown = useMemo(() => {
    const term = q.trim().toLowerCase();
    return matches.filter((m) => {
      if (filter !== "all" && m.result !== filter) return false;
      if (!term) return true;
      return `${m.opponent} ${m.event_name} ${date(m.date, tag)} ${m.played_at ? dateTime(m.played_at, tag) : ""}`
        .toLowerCase()
        .includes(term);
    });
  }, [matches, q, filter, tag]);

  const rows = full ? shown : shown.slice(0, 6);

  return (
    <section className="panel rise" style={{ "--d": "200ms", marginTop: 16 } as CSSProperties}>
      {/* On /me/matches the page already says "Match history" and the count, so
          the panel opens straight onto the toolbar instead of repeating it. */}
      {!full && (
        <div className="between">
          <div>
            <h2 className="h3">{t("Match history")}</h2>
            <p className="muted" style={{ fontSize: 12.5 }}>
              {t(matches.length === 1 ? "{n} rated match" : "{n} rated matches", { n: matches.length })}{" "}
              ·{" "}
              {card.calibrated
                ? card.season.name
                : card.provisional
                  ? t("Provisional")
                  : t("Calibrating")}
            </p>
          </div>
          {matches.length > rows.length && (
            <Link className="link" href={own ? "/me/matches" : `/players/${card.user_id}/matches`}>
              {t("All {n} matches →", { n: matches.length })}
            </Link>
          )}
        </div>
      )}

      {full && matches.length > 0 && (
        <div className="mtoolbar">
          <span className="input-wrap">
            <input
              className="input"
              type="search"
              placeholder={t("Search opponent, event or date…")}
              autoComplete="off"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
          </span>
          <div className="filters">
            {(["all", "win", "loss"] as const).map((f) => (
              <button
                key={f}
                type="button"
                className={filter === f ? "fbtn is-active" : "fbtn"}
                onClick={() => setFilter(f)}
              >
                {t(f === "all" ? "All" : f === "win" ? "Wins" : "Losses")}
              </button>
            ))}
          </div>
        </div>
      )}

      {matches.length === 0 ? (
        <div className="empty" style={{ marginTop: 14 }}>
          {own
            ? t("No rated matches yet. Rank Points appear once a tournament’s bracket is synced — 5 rated matches reveal your RP in Everyone; 15 put you on the official board.")
            : t("No rated matches yet this season.")}
        </div>
      ) : rows.length === 0 ? (
        <div className="empty" style={{ marginTop: 14 }}>
          {t("No matches fit that search. Try another opponent or event.")}
        </div>
      ) : (
        <div className="mlist" style={{ marginTop: 12 }}>
          {rows.map((m) => (
            <article key={m.id} className={`match is-${m.result}`}>
              <span className="match__bar" />
              <span className="match__res">
                {t(m.result === "win" ? "Win" : m.result === "loss" ? "Loss" : "Draw")}
              </span>
              <span className="match__opp">
                <span className="match__vs">
                  <span className="pre">vs</span>
                  <span className="match__name">{m.opponent}</span>
                  {(m.points_for > 0 || m.points_against > 0) && (
                    <span className="match__score" title={t("Points won – points lost")}>
                      {m.points_for}–{m.points_against}
                    </span>
                  )}
                </span>
                <span className="match__meta">
                  {m.stage === "group" || m.stage === "bracket" ? (
                    <span className={`match__stage${m.stage === "bracket" ? " is-bracket" : ""}`}>
                      {t(m.stage === "bracket" ? "Top cut" : "Group stage")}
                    </span>
                  ) : null}
                  <span>{m.event_name || t("Unnamed event")}</span> ·{" "}
                  <span title={m.played_at ? t("When the bracket recorded this match") : undefined}>
                    {m.played_at
                      ? t("recorded {date}", { date: dateTime(m.played_at, tag) })
                      : date(m.date, tag)}
                  </span>
                </span>
              </span>
              <span className="match__delta">
                {m.rp_delta === null ? "—" : signed(m.rp_delta)}
              </span>
            </article>
          ))}
        </div>
      )}
    </section>
  );
}

// signed is how every ± number on these pages is printed: a plus on the way up,
// the minus the number already carries on the way down.
function signed(n: number): string {
  return n > 0 ? `+${n.toLocaleString()}` : n.toLocaleString();
}

// date renders an ISO timestamp as "3 Oct 2026" — short, unambiguous, and the
// same string on every row (the mockup's "Oct 3, 2026" read as US-only).
export function date(iso: string, locale?: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleDateString(locale ?? "en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
    timeZone: CLUB_ZONE,
  });
}

// dateTime prints the bracket's recorded timestamp: the day and the clock time,
// so a history row answers "when was this result recorded?", not only which day
// the event ran (R11.2).
export function dateTime(iso: string, locale?: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(locale ?? "en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    timeZone: CLUB_ZONE,
  });
}

// sparkline draws the season's ±RP added up: an opening zero and a point per
// match that stored one, so the last point is the total the line describes. The
// anchor is arbitrary — the curve is normalised to its own range, so starting at
// the base rating would draw the same picture — which keeps the client from
// hard-coding a number only the engine owns. Null until there is a line to draw.
function sparkline(matches: HistoryMatch[]) {
  // The history arrives newest first, in the order the season was graded. The
  // line walks that list as it is, so the graph and the rows below it always
  // describe the same sequence — the last match played is the leftmost point
  // (R11.2).
  const played = matches.filter((m) => m.rp_delta !== null);
  if (played.length < 2) return null;

  const series = [0];
  for (const m of played) series.push(series[series.length - 1] + (m.rp_delta as number));

  const min = Math.min(...series);
  const max = Math.max(...series);
  const span = max - min || 1;
  const y = (r: number) => +(60 - 6 - ((r - min) / span) * 48).toFixed(1);
  const points = series.map((r, i) => [((i / (series.length - 1)) * 600).toFixed(1), y(r)]);
  const line = points.map(([px, py]) => `${px},${py}`).join(" ");

  return {
    line,
    area: `M${line.replace(/ /g, " L")} L600,60 L0,60 Z`,
    played: played.length,
    change: series[series.length - 1] - series[0],
  };
}
