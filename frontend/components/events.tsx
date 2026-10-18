"use client";

// The events a signed-in player can join, and what was played on one (R2/R6).
//
// The panels take everything as props — the page above them owns the loading —
// because the same two panels are drawn for a player (/events, `/events` only
// lists open and closed events) and for an admin (/admin, which lists drafts
// too). Only the callers differ.

import { useEffect, useState } from "react";
import { EventMatchesResult, eventMatches, EventView, gFormat, MatchPlayer, MatchRow, RegistrationView, Season } from "@/lib/api";
import { dot, fmtDateTime, fmtPrice, stagger, statusColor, statusLabel } from "@/lib/ui";

export function EventsPanel(props: {
  season: Season | null;
  events: EventView[];
  mine: RegistrationView[];
  busy: boolean;
  token: string;
  username: string;
  onRegister: (id: string) => void;
  onRefresh: () => void;
}) {
  const [viewingId, setViewingId] = useState<string | null>(null);
  const viewing = props.events.find((ev) => ev.id === viewingId) || null;
  return (
    <section>
      <div className="section-head">
        <h2 className="h2">
          Events {props.season ? <span className="muted">· {props.season.name}</span> : null}
        </h2>
        <button className="btn btn--ghost btn--sm" onClick={props.onRefresh}>Refresh</button>
      </div>
      {props.events.length === 0 ? (
        <p className="empty">No events open yet. Check back soon.</p>
      ) : (
        <div className="card-grid">
          {props.events.map((ev, idx) => {
            const open = ev.status === "open";
            const mineHere = props.mine.find((r) => r.event.id === ev.id);
            const isViewing = ev.id === viewingId;
            return (
              <article key={ev.id} className="card card--hover rise" style={stagger(idx)}>
                <div className="between">
                  <h3 className="card-title">{ev.name}</h3>
                  <span className="status" style={dot(statusColor(ev.status))}>{statusLabel(ev.status)}</span>
                </div>
                <p className="muted">{fmtDateTime(ev.date)}</p>
                <p className="muted">
                  {ev.location || "TBA"} · <strong>{gFormat(ev.deck_size)}</strong>
                  {ev.is_rated ? " · rated" : " · friendly"}
                </p>
                <p className="price">{ev.price_idr > 0 ? fmtPrice(ev.price_idr) : "Free"}</p>
                {ev.challonge_url && (
                  <div className="row">
                    <a className="link" href={ev.challonge_url} target="_blank" rel="noreferrer">Bracket ↗</a>
                    <button className="btn btn--ghost btn--sm"
                      onClick={() => setViewingId(isViewing ? null : ev.id)}>
                      {isViewing ? "Hide matches" : "View matches"}
                    </button>
                  </div>
                )}
                <div className="card-foot">
                  {mineHere ? (
                    <span className="muted">You are registered · {statusLabel(mineHere.status)}</span>
                  ) : open ? (
                    <button className="btn btn--primary btn--block" disabled={props.busy}
                      onClick={() => props.onRegister(ev.id)}>Register</button>
                  ) : (
                    <span className="muted">Registration closed</span>
                  )}
                </div>
              </article>
            );
          })}
        </div>
      )}
      {viewing && (
        <EventMatchesPanel key={viewing.id} token={props.token} ev={viewing} username={props.username} onClose={() => setViewingId(null)} />
      )}
    </section>
  );
}

/* ---------- R6.6 view all matches ---------- */

export function EventMatchesPanel(props: { token: string; ev: EventView; username: string; onClose: () => void }) {
  const [res, setRes] = useState<EventMatchesResult | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  // Same shape as the loaders elsewhere: an inner async fn so no state is set
  // synchronously in the effect body. Callers key this panel by event id, so a
  // different event mounts a fresh panel already in the `loading` state.
  useEffect(() => {
    let alive = true;
    async function load() {
      try {
        const r = await eventMatches(props.token, props.ev.id);
        if (!alive) return;
        setRes(r);
        setError("");
      } catch (ex) {
        if (!alive) return;
        setError(ex instanceof Error ? ex.message : "Failed to load matches");
      } finally {
        if (alive) setLoading(false);
      }
    }
    load();
    return () => {
      alive = false;
    };
  }, [props.token, props.ev.id]);

  const group = (res?.matches || []).filter((m) => m.stage === "group");
  const bracket = (res?.matches || []).filter((m) => m.stage === "bracket");

  return (
    <section className="panel panel--cream rise" style={{ marginTop: 18 }}>
      <div className="between">
        <h2 className="h3">
          Matches · {props.ev.name}
          {res ? (
            <span className="muted" style={{ fontWeight: 400 }}>
              {" "}· {group.length} group match{group.length === 1 ? "" : "es"}
              {bracket.length > 0 ? ` · ${bracket.length} final match${bracket.length === 1 ? "" : "es"}` : ""}
            </span>
          ) : null}
        </h2>
        <div className="row" style={{ alignItems: "center" }}>
          {res?.bracket_url ? (
            <a className="link" href={res.bracket_url} target="_blank" rel="noreferrer">Full bracket ↗</a>
          ) : null}
          <button className="btn btn--ghost btn--sm" onClick={props.onClose}>Close</button>
        </div>
      </div>

      {loading && (
        <div className="stack" style={{ marginTop: 12 }}>
          <div className="skeleton" style={{ height: 40 }} />
          <div className="skeleton" style={{ height: 40 }} />
          <div className="skeleton" style={{ height: 40 }} />
        </div>
      )}

      {!loading && error && (
        <p className="alert alert--err" style={{ marginTop: 12 }}>Could not load matches: {error}</p>
      )}

      {!loading && !error && (!res || res.matches.length === 0) && (
        <p className="empty" style={{ marginTop: 12 }}>No matches have been played on this bracket yet.</p>
      )}

      {!loading && !error && res && res.matches.length > 0 && (
        <>
          <p className="match-legend">
            <span className="win-mark">✓</span>
            <span>winner</span>
            <span className="match-name is-you">name</span>
            <span>your match</span>
          </p>
          {group.length > 0 && (
            <MatchStageSection
              title="Group stage"
              subtitle={`round robin · ${group.length} match${group.length === 1 ? "" : "es"}`}
              rows={group}
              username={props.username}
            />
          )}
          {bracket.length > 0 && (
            <MatchStageSection
              title="Final stage"
              subtitle={`double elimination · ${bracket.length} match${bracket.length === 1 ? "" : "es"}`}
              rows={bracket}
              username={props.username}
            />
          )}
        </>
      )}
    </section>
  );
}

function MatchStageSection(props: { title: string; subtitle: string; rows: MatchRow[]; username: string }) {
  return (
    <div style={{ marginTop: 16 }}>
      <h3 className="card-title" style={{ margin: "0 0 8px" }}>
        {props.title} <span className="muted" style={{ fontWeight: 400 }}>· {props.subtitle}</span>
      </h3>
      <div className="match-list">
        {props.rows.map((m) => (
          <MatchRowView key={m.id} m={m} username={props.username} />
        ))}
      </div>
    </div>
  );
}

function MatchRowView({ m, username }: { m: MatchRow; username: string }) {
  const done = m.state === "complete";
  // A draw is a scoreless/tied no-show: neither name gets the ✓, and the sync
  // leaves the match out of Rank Points (R10.4).
  const p1Win = done && !m.draw && m.winner === "player1";
  const p2Win = done && !m.draw && m.winner === "player2";
  return (
    <div className="match-row">
      <PlayerSideCell p={m.player1} win={p1Win} dim={done && p2Win} username={username} align="left" />
      <span className="match-score">
        {done ? (
          m.draw ? (
            <>
              {m.scores || "0 - 0"}
              <em className="match-draw"> · draw, not rated</em>
            </>
          ) : (
            m.scores || "win"
          )
        ) : (
          <em className="match-state">{m.state || "pending"}</em>
        )}
      </span>
      <PlayerSideCell p={m.player2} win={p2Win} dim={done && p1Win} username={username} align="right" />
    </div>
  );
}

// One side of a match row. ONE highlight colour (the lime accent) and ONE mark
// (✓) carry the meaning: the winner gets a ✓ next to a bold name (the loser is
// dimmed), and the signed-in user's own name gets the lime highlight so they
// can spot their matches at a glance.
function PlayerSideCell(props: {
  p?: MatchPlayer;
  win: boolean;
  dim: boolean;
  username: string;
  align: "left" | "right";
}) {
  const { p, win, dim, username, align } = props;
  if (!p?.name) {
    return <span className="match-name">—</span>;
  }
  const isYou = !!username && p.name.trim().toLowerCase() === username.trim().toLowerCase();
  const cls = `match-name${dim ? " is-dim" : ""}${win ? " is-win" : ""}${isYou ? " is-you" : ""}`;
  return (
    <span className="match-side" style={{ justifyContent: align === "left" ? "flex-start" : "flex-end" }}>
      <span className={cls}>{p.name}</span>
      {win && <span className="win-mark">✓</span>}
    </span>
  );
}
