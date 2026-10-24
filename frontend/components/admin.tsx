"use client";

// The admin's half of the signed-in app (R1.6/R2/R5/R10): seasons, events, and
// the two buttons that push an event's bracket into the season's Rank Points.
//
// Like the player panels, these take the data as props — /admin owns the
// loading, this owns the actions. The review screen is pulled in on demand: it
// carries the QR renderer and only an admin ever opens it.

import { FormEvent, useEffect, useState } from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import {
  AdminUser,
  AdminUserFilter,
  adminResetPassword,
  adminSettings,
  adminSyncRatings,
  adminSyncToBracket,
  createEvent,
  createSeason,
  EventView,
  gFormat,
  listUsers,
  Season,
  setDefaultSeason,
  setUserDisabled,
  setUserRole,
  setUsername,
  updateEvent,
} from "@/lib/api";
import { EventMatchesPanel } from "@/components/events";
import { localeTag, useT } from "@/lib/i18n";
import { dot, fmtDateTime, fmtPrice, stagger, statusColor, statusLabel } from "@/lib/ui";

const AdminReview = dynamic(
  () => import("@/components/bey").then((m) => m.AdminReview),
  { ssr: false },
);

// The join link/QR carries the QR renderer too, so it is loaded on demand the
// same way (an admin may never open one).
const JoinShare = dynamic(
  () => import("@/components/bey").then((m) => m.JoinShare),
  { ssr: false },
);

export function AdminPanel(props: {
  token: string;
  seasons: Season[];
  events: EventView[];
  username: string;
  // D87 — staff (desk) get the review tools only; admins get the full page.
  isAdmin: boolean;
  onSeasonsChanged: () => void;
  onStatus: (id: string, status: string) => void;
  onAdminEvents: () => void;
  onReview: (eventId: string) => void;
}) {
  const { locale, t } = useT();
  const [syncing, setSyncing] = useState<string | null>(null);
  const [syncMsg, setSyncMsg] = useState<{ id: string; text: string; ok: boolean; bracketUrl?: string } | null>(null);
  const [ratingMsg, setRatingMsg] = useState<{ id: string; text: string; ok: boolean } | null>(null);
  const [viewingMatchesId, setViewingMatchesId] = useState<string | null>(null);
  const [editingId, setEditingId] = useState<string | null>(null);
  // D93 — completed events are history, so they stay out of the working list
  // until an admin asks for them. Staff never receive them from the API.
  const [showCompleted, setShowCompleted] = useState(false);
  const workingEvents = props.events.filter((ev) => ev.status !== "completed");
  const completedEvents = props.events.filter((ev) => ev.status === "completed");
  const visibleEvents = props.isAdmin && showCompleted
    ? [...workingEvents, ...completedEvents]
    : workingEvents;

  // R10: fold the bracket's finished matches into the season's Rank Points.
  // Idempotent, so the button doubles as the "did everything land?" repair.
  async function syncRatings(evId: string) {
    setSyncing(evId);
    setRatingMsg(null);
    try {
      const res = await adminSyncRatings(props.token, evId);
      setRatingMsg({ id: evId, text: res.message, ok: true });
    } catch (ex) {
      setRatingMsg({ id: evId, text: ex instanceof Error ? ex.message : t("Rating sync failed"), ok: false });
    } finally {
      setSyncing(null);
    }
  }

  // Event-card Challonge action: add every CONFIRMED participant to the event's
  // linked bracket (D56 — the admin builds the bracket in the club's community;
  // an event with no link is a 409). Idempotent.
  async function syncBracket(evId: string) {
    setSyncing(evId);
    setSyncMsg(null);
    try {
      const res = await adminSyncToBracket(props.token, evId);
      setSyncMsg({ id: evId, text: res.message, ok: true, bracketUrl: res.bracket_url });
      props.onAdminEvents(); // refresh so the card shows the new bracket link
    } catch (ex) {
      setSyncMsg({ id: evId, text: ex instanceof Error ? ex.message : t("Challonge sync failed"), ok: false });
    } finally {
      setSyncing(null);
    }
  }

  return (
    <section>
      {/* The account switchboard lives on its own page (/admin/accounts): in a
          third grid column it was too narrow for a name, its counts and three
          buttons, on a desktop as much as on a phone. */}
      <div className="section-head" style={{ marginTop: 0 }}>
        <h2 className="h2">{t(props.isAdmin ? "Admin" : "Desk")}</h2>
        {props.isAdmin && (
          <Link className="btn btn--ghost btn--sm" href="/admin/accounts">{t("Manage accounts")}</Link>
        )}
      </div>
      {props.isAdmin && (
        <div className="card-grid">
          <SeasonForm token={props.token} seasons={props.seasons} onChanged={props.onSeasonsChanged} />
          <DefaultSeasonForm token={props.token} seasons={props.seasons} />
          <EventForm token={props.token} seasons={props.seasons} onCreated={props.onSeasonsChanged} />
        </div>
      )}

      <div className="section-head">
        <h2 className="h2">{t("All events")}</h2>
        <div className="row" style={{ alignItems: "center" }}>
          {props.isAdmin && completedEvents.length > 0 && (
            <button
              className="btn btn--ghost btn--sm"
              aria-expanded={showCompleted}
              onClick={() => setShowCompleted((shown) => !shown)}
            >
              {t(showCompleted ? "Hide completed ({n})" : "Show completed ({n})", {
                n: completedEvents.length,
              })}
            </button>
          )}
          <button className="btn btn--ghost btn--sm" onClick={props.onAdminEvents}>{t("Load all events")}</button>
        </div>
      </div>
      <div className="card-grid">
        {visibleEvents.map((ev, idx) => (
          <article key={ev.id} className="card card--hover rise" style={stagger(idx)}>
            <div className="card-head">
              <h3 className="card-title">{ev.name}</h3>
              <span className="status" style={dot(statusColor(ev.status))}>{t(statusLabel(ev.status))}</span>
            </div>
            <p className="muted">{fmtDateTime(ev.date, localeTag(locale))} · {fmtPrice(ev.price_idr)} · {gFormat(ev.deck_size)}</p>
            <p className="muted">{t("Season: {name}", { name: ev.season_name || ev.season_id })}</p>
            {ev.registration_counts && (
              <div className="event-counts">
                <span className="chip">{t("{n} registered", { n: ev.registration_counts.registered })}</span>
                <span className="chip">{t("{n} accepted", { n: ev.registration_counts.accepted })}</span>
                <span className="chip">{t("{n} in Challonge", { n: ev.registration_counts.in_bracket })}</span>
                {ev.registration_counts.late > 0 && (
                  <span className="chip chip--warn">{t("{n} late", { n: ev.registration_counts.late })}</span>
                )}
              </div>
            )}
            {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
              <a className="link"
                href={(syncMsg?.id === ev.id && syncMsg.bracketUrl) || ev.challonge_url || undefined}
                target="_blank" rel="noreferrer">
                {t("Challonge bracket ↗")}
              </a>
            )}
            {props.isAdmin && !ev.challonge_url && (
              <p className="muted">
                {t("No Challonge bracket linked yet — edit this event to add the URL. Registration and desk verification work now; players enter the bracket once the link exists.")}
              </p>
            )}
            <div className="row" style={{ alignItems: "center" }}>
              {props.isAdmin && (
                <button className="btn btn--ghost btn--sm"
                  onClick={() => setEditingId(editingId === ev.id ? null : ev.id)}>
                  {t(editingId === ev.id ? "Close edit" : "Edit event")}
                </button>
              )}
              {props.isAdmin &&
                ["draft", "open", "closed", "completed"].map((st) => (
                  <button key={st} className="btn btn--ghost btn--sm"
                    disabled={ev.status === st}
                    onClick={() => props.onStatus(ev.id, st)}>
                    {t(statusLabel(st))}
                  </button>
                ))}
              <button className="btn btn--ghost btn--sm"
                onClick={() => props.onReview(ev.id)}>
                {t("Review registrations")}
              </button>
              {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
                <button className="btn btn--ghost btn--sm"
                  onClick={() => setViewingMatchesId(viewingMatchesId === ev.id ? null : ev.id)}>
                  {t(viewingMatchesId === ev.id ? "Hide matches" : "View matches")}
                </button>
              )}
              {props.isAdmin && (
                <>
                  <button className="btn btn--soft btn--sm"
                    title={ev.challonge_url
                      ? t("Adds every verified player to the event's linked Challonge bracket. The bracket itself is built in the club's community on Challonge.")
                      : t("Add a Challonge link to this event first — the app never creates a tournament.")}
                    disabled={syncing === ev.id || !ev.challonge_url}
                    onClick={() => syncBracket(ev.id)}>
                    {syncing === ev.id ? t("Syncing…") : t("Sync players to bracket")}
                  </button>
                  {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
                    <button className="btn btn--soft btn--sm"
                      title={t("Reads the bracket's finished matches and applies any new ones to the season's Rank Points. Safe to press again.")}
                      disabled={syncing === ev.id}
                      onClick={() => syncRatings(ev.id)}>
                      {syncing === ev.id ? t("Syncing…") : t("Sync results → RP")}
                    </button>
                  )}
                </>
              )}
            </div>
            {syncMsg?.id === ev.id && (
              <p className={syncMsg.ok ? "alert alert--ok" : "alert alert--err"}>{syncMsg.text}</p>
            )}
            {ratingMsg?.id === ev.id && (
              <p className={ratingMsg.ok ? "alert alert--ok" : "alert alert--err"}>{ratingMsg.text}</p>
            )}
            {/* R2.4 — the link the admin shares into the group chat, and the QR
                printed on whatever gets handed out. */}
            <JoinShare ev={ev} />
            {props.isAdmin && editingId === ev.id && (
              <EventEditForm
                token={props.token}
                ev={ev}
                seasons={props.seasons}
                onSaved={() => { setEditingId(null); props.onAdminEvents(); }}
                onCancel={() => setEditingId(null)}
              />
            )}
          </article>
        ))}
      </div>
      {(() => {
        const v = props.events.find((ev) => ev.id === viewingMatchesId);
        return v ? (
          <EventMatchesPanel key={v.id} token={props.token} ev={v} username={props.username} onClose={() => setViewingMatchesId(null)} />
        ) : null;
      })()}
    </section>
  );
}

// The review screen, opened from an event card. Kept here so /admin does not
// have to know about the QR renderer.
export function AdminReviewModal(props: { token: string; eventId: string; onClose: () => void }) {
  return <AdminReview token={props.token} eventId={props.eventId} onClose={props.onClose} />;
}

// roleLabel is the chip's spelling, kept in the same lowercase voice as the
// existing "admin"/"participant" chips (D87 adds "desk").
function roleLabel(role: AdminUser["role"]): string {
  if (role === "admin") return "admin";
  if (role === "staff") return "desk";
  return "participant";
}

// D96 — does a row still belong in the active filter? Used after an action so
// the chip cannot keep showing an account it no longer matches.
function matchesUserFilter(filter: AdminUserFilter | "", u: AdminUser): boolean {
  switch (filter) {
    case "":
      return true;
    case "disabled":
      return u.disabled;
    case "reset_requested":
      return u.password_reset_requested;
    case "never_played":
      return u.games === 0 && u.registrations === 0;
    default:
      return u.role === filter;
  }
}

// D96 — the account filters, in the order an admin looks for them: everyone,
// the three roles, then the two states that need action.
const USER_FILTERS: { value: AdminUserFilter | ""; label: string; hint?: string }[] = [
  { value: "", label: "All" },
  { value: "participant", label: "Player" },
  { value: "staff", label: "Desk" },
  { value: "admin", label: "Admin" },
  { value: "disabled", label: "Disabled" },
  { value: "reset_requested", label: "Wants reset" },
  {
    value: "never_played",
    label: "Never played",
    hint: "Never played — no rated games and no registrations",
  },
];

// R1.6/R1.8 — the switchboard: an existing admin grants the admin role in-app,
// sees what each account has actually done, and can switch an abusive account
// off without deleting the history it accumulated.
export function UsersCard(props: { token: string }) {
  const { t } = useT();
  const [users, setUsers] = useState<AdminUser[] | null>(null);
  // D96 — one chip at a time: all, a role, disabled, or waiting on a reset.
  const [filter, setFilter] = useState<AdminUserFilter | "">("");
  // Which filter the loaded rows belong to: clicking a chip makes the rows
  // stale until the fetch for the new filter lands, and *that* is what draws
  // the skeleton — not a second piece of loading state.
  const [loadedFilter, setLoadedFilter] = useState<AdminUserFilter | "" | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  // R1.7 — the temporary password, shown once for the admin to hand over. It
  // stays attached to the row that produced it (D95): on a long account list
  // a banner at the bottom of the card is off-screen exactly when it matters.
  const [temp, setTemp] = useState<{ id: string; username: string; password: string } | null>(null);
  // D86 — inline rename: one row at a time, so no second dialog or page.
  const [renaming, setRenaming] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState("");

  useEffect(() => {
    let alive = true;
    listUsers(props.token, filter || undefined)
      .then((res) => {
        if (!alive) return;
        setUsers(res.users);
        setLoadedFilter(filter);
      })
      .catch((ex) => { if (alive) setErr(ex instanceof Error ? ex.message : t("Could not load users")); });
    return () => { alive = false; };
  }, [props.token, filter, t]);

  const fresh = users !== null && loadedFilter === filter;

  // Swap one row after an action. If the action pushed it out of the active
  // filter, drop it instead — except for a reset, whose row must stay while
  // the one-time password is on screen.
  function applyRow(next: AdminUser, keep = false) {
    setUsers((prev) => {
      if (!prev) return prev;
      if (!keep && !matchesUserFilter(filter, next)) {
        return prev.filter((x) => x.id !== next.id);
      }
      return prev.map((x) => (x.id === next.id ? next : x));
    });
  }

  // D87 — one control for all three roles. The role rides in the token, so the
  // change takes effect on the member's next sign-in.
  async function setRole(u: AdminUser, role: AdminUser["role"]) {
    if (role === u.role) return;
    setBusy(u.id);
    setErr("");
    setMsg("");
    try {
      const res = await setUserRole(props.token, u.id, role);
      applyRow(res.user);
      setMsg(res.message);
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Could not change the role"));
    } finally {
      setBusy(null);
    }
  }

  // Disabling is not deleting: the account stops being able to sign in or
  // register, and every registration and match it already has stays where it is.
  async function toggleDisabled(u: AdminUser) {
    setBusy(u.id);
    setErr("");
    setMsg("");
    try {
      const res = await setUserDisabled(props.token, u.id, !u.disabled);
      applyRow(res.user);
      setMsg(res.message);
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Could not change the account"));
    } finally {
      setBusy(null);
    }
  }

  // D86 — rename an account. The server normalizes the name and answers with
  // the stored spelling; the renamed player keeps the old name in their current
  // session until they sign in again.
  async function rename(u: AdminUser) {
    setBusy(u.id);
    setErr("");
    setMsg("");
    try {
      const res = await setUsername(props.token, u.id, renameValue);
      applyRow(res.user);
      setMsg(res.message);
      setRenaming(null);
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Could not change the username"));
    } finally {
      setBusy(null);
    }
  }

  async function reset(u: AdminUser) {
    setBusy(u.id);
    setErr("");
    setMsg("");
    setTemp(null);
    try {
      const res = await adminResetPassword(props.token, u.id);
      // Keep the row even if it just left the active filter: the one-time
      // password is rendered inside it and must not vanish with the chip.
      applyRow(res.user, true);
      // The inline temp box already says what the server message says; a
      // second copy at the bottom of the card would only be another scroll.
      setTemp({ id: u.id, username: res.user.username, password: res.password });
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Could not reset the password"));
    } finally {
      setBusy(null);
    }
  }

  return (
    <section className="card">
      <h3 className="card-title">{t("Accounts")}</h3>
      <p className="muted">
        {t("Admins run the league; desk staff only handle registrations, check-in and bracket entry. A changed role takes effect the next time that person signs in. Disabling an account keeps its registrations and matches — it only stops the sign-in. If someone is locked out, issue them a temporary password.")}
      </p>
      <div className="user-filters" role="group" aria-label={t("Filter accounts")}>
        {USER_FILTERS.map((f) => (
          <button
            key={f.value || "all"}
            type="button"
            className="user-filter-chip"
            aria-pressed={filter === f.value}
            title={f.hint ? t(f.hint) : undefined}
            onClick={() => setFilter(f.value)}
          >
            {t(f.label)}
          </button>
        ))}
      </div>
      {!fresh ? (
        err ? <p className="alert alert--err">{err}</p> : <div className="skeleton" style={{ height: 52 }} />
      ) : (users ?? []).length === 0 ? (
        <p className="muted">{t("No accounts match this filter.")}</p>
      ) : (
        <div className="stack" style={{ gap: 6 }}>
          {(users ?? []).map((u) => (
            <div key={u.id} className="user-row">
              <span className="user-who">
                {renaming === u.id ? (
                  <span className="row" style={{ gap: 8, alignItems: "center" }}>
                    <input
                      className="input"
                      style={{ maxWidth: 220 }}
                      value={renameValue}
                      minLength={3}
                      maxLength={20}
                      autoFocus
                      onChange={(e) => setRenameValue(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") rename(u);
                        if (e.key === "Escape") setRenaming(null);
                      }}
                    />
                    <span className="faint" style={{ fontSize: 11.5 }}>
                      {t("3–20 · letters, numbers, spaces, . _ ' -")}
                    </span>
                  </span>
                ) : (
                  <span className="board-name">
                    {u.username}
                    <em className="chip chip--lime">{t(roleLabel(u.role))}</em>
                    {u.disabled && <em className="chip chip--err">{t("disabled")}</em>}
                    {u.password_reset_requested && <em className="chip chip--warn">{t("wants reset")}</em>}
                  </span>
                )}
                <span className="board-record">{u.email}</span>
                <span className="board-record">
                  {t(u.games === 1 ? "{n} game" : "{n} games", { n: u.games })} ·{" "}
                  {t(u.registrations === 1 ? "{n} registration" : "{n} registrations", { n: u.registrations })}
                </span>
              </span>
              <span className="user-actions">
                {renaming === u.id ? (
                  <>
                    <button className="btn btn--ghost btn--sm" disabled={busy === u.id} onClick={() => rename(u)}>
                      {busy === u.id ? t("Working…") : t("Save name")}
                    </button>
                    <button className="btn btn--ghost btn--sm" disabled={busy === u.id} onClick={() => setRenaming(null)}>
                      {t("Cancel")}
                    </button>
                  </>
                ) : (
                  <>
                    <button className="btn btn--ghost btn--sm" disabled={busy === u.id}
                      onClick={() => { setRenaming(u.id); setRenameValue(u.username); setErr(""); setMsg(""); }}>
                      {t("Rename")}
                    </button>
                    <button className="btn btn--ghost btn--sm" disabled={busy === u.id} onClick={() => reset(u)}>
                      {busy === u.id ? t("Working…") : t("Reset password")}
                    </button>
                    <select
                      className="input"
                      style={{ width: "auto" }}
                      value={u.role}
                      disabled={busy === u.id}
                      aria-label={t("Role")}
                      onChange={(e) => setRole(u, e.target.value as AdminUser["role"])}
                    >
                      <option value="participant">{t("Participant")}</option>
                      <option value="staff">{t("Desk")}</option>
                      <option value="admin">{t("Admin")}</option>
                    </select>
                    <button className="btn btn--ghost btn--sm" disabled={busy === u.id} onClick={() => toggleDisabled(u)}>
                      {busy === u.id ? t("Working…") : t(u.disabled ? "Enable" : "Disable")}
                    </button>
                  </>
                )}
              </span>
              {temp?.id === u.id && (
                <p className="temp-pw" role="status">
                  {t("Temporary password for")} <strong>{temp.username}</strong>:{" "}
                  <code>{temp.password}</code>
                  <br />
                  <span className="muted">{t("Shown once — pass it on; they change it after signing in.")}</span>
                </p>
              )}
            </div>
          ))}
        </div>
      )}
      {msg && <p className="alert alert--ok">{msg}</p>}
      {fresh && err && <p className="alert alert--err">{err}</p>}
    </section>
  );
}

function SeasonForm(props: { token: string; seasons: Season[]; onChanged: () => void }) {
  const { t } = useT();
  const [name, setName] = useState("");
  const [start, setStart] = useState("");
  const [end, setEnd] = useState("");
  const [err, setErr] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setErr("");
    if (!start || !end || end <= start) { setErr(t("End date must be after start date")); return; }
    try {
      await createSeason(props.token, {
        name,
        starts_at: new Date(start + "T00:00:00").toISOString(),
        ends_at: new Date(end + "T00:00:00").toISOString(),
      });
      setName(""); setStart(""); setEnd("");
      props.onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Failed to create season"));
    }
  }

  return (
    <form className="card" onSubmit={submit}>
      <h3 className="card-title">{t("New season")}</h3>
      <p className="muted">{t("Existing: {names}", { names: props.seasons.map((s) => s.name).join(", ") || t("none") })}</p>
      <input className="input" placeholder={t("Name e.g. 2026-1")} value={name} onChange={(e) => setName(e.target.value)} required />
      <label className="field">{t("Start")} <input className="input" type="date" value={start} onChange={(e) => setStart(e.target.value)} required /></label>
      <label className="field">{t("End")} <input className="input" type="date" value={end} onChange={(e) => setEnd(e.target.value)} required /></label>
      {err && <p className="alert alert--err">{err}</p>}
      <button className="btn btn--primary" type="submit">{t("Create season")}</button>
    </form>
  );
}

// R9.7/D77 — the one setting that changes what a stranger sees first. The API
// is the guard (admin-only); this card is the only place to change it.
function DefaultSeasonForm(props: { token: string; seasons: Season[] }) {
  const { t } = useT();
  const [pinned, setPinned] = useState("");
  const [effective, setEffective] = useState<Season | null>(null);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");
  const [msg, setMsg] = useState("");

  useEffect(() => {
    let live = true;
    adminSettings(props.token)
      .then((res) => {
        if (!live) return;
        setPinned(res.default_season_id);
        setEffective(res.effective_season);
      })
      .catch((ex) => {
        if (live) setErr(ex instanceof Error ? ex.message : t("Could not load the default season"));
      });
    return () => {
      live = false;
    };
  }, [props.token, t]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setErr("");
    setMsg("");
    try {
      const res = await setDefaultSeason(props.token, pinned);
      setPinned(res.default_season_id);
      setEffective(res.effective_season);
      setMsg(
        res.effective_season
          ? t("Saved — the public board now shows {name}.", { name: res.effective_season.name })
          : t("Saved — create a season to give the public board something to show."),
      );
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Could not save the default season"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="card" onSubmit={submit}>
      <h3 className="card-title">{t("Public board")}</h3>
      <p className="muted">
        {t("Which season the leaderboard shows to everyone. Automatic follows the season whose dates cover today.")}
      </p>
      <label className="field">
        {t("Default season")}
        <select className="input" value={pinned} onChange={(e) => setPinned(e.target.value)}>
          <option value="">{t("Automatic — {name}", { name: effective?.name ?? t("latest") })}</option>
          {props.seasons.map((s) => (
            <option key={s.id} value={s.id}>{s.name}</option>
          ))}
        </select>
      </label>
      {err && <p className="alert alert--err">{err}</p>}
      {msg && <p className="alert alert--ok">{msg}</p>}
      <button className="btn btn--primary" type="submit" disabled={saving}>
        {saving ? t("Saving…") : t("Save default")}
      </button>
    </form>
  );
}

function EventForm(props: { token: string; seasons: Season[]; onCreated: () => void }) {
  const { t } = useT();
  const [seasonId, setSeasonId] = useState("");
  const [name, setName] = useState("");
  const [date, setDate] = useState("");
  const [location, setLocation] = useState("");
  const [price, setPrice] = useState("50000");
  const [deck, setDeck] = useState("1"); // G format
  const [status, setStatus] = useState<string>("draft");
  const [link, setLink] = useState("");
  const [err, setErr] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setErr("");
    const deckSize = Number(deck);
    if (!seasonId || !name || !date) { setErr(t("Season, name and date are required")); return; }
    if (!Number.isInteger(deckSize) || deckSize < 1) { setErr(t("Format must be 1G or more (1G = 1 bey, 3G = 3 beys…)")); return; }
    try {
      await createEvent(props.token, {
        season_id: seasonId,
        name,
        date: new Date(date).toISOString(),
        location,
        price_idr: Number(price) || 0,
        deck_size: deckSize,
        status: status as EventView["status"],
        // is_rated is left to the server: every event made here is rated (D36).
        challonge_url: link || null,
      });
      setName(""); setDate(""); setLocation(""); setLink(""); setStatus("draft");
      props.onCreated();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Failed to create event"));
    }
  }

  return (
    <form className="card" onSubmit={submit}>
      <h3 className="card-title">{t("New event")}</h3>
      <select className="input" value={seasonId} onChange={(e) => setSeasonId(e.target.value)} required>
        <option value="">{t("Season…")}</option>
        {props.seasons.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
      </select>
      <input className="input" placeholder={t("Event name")} value={name} onChange={(e) => setName(e.target.value)} required />
      <label className="field">{t("Date & time")}
        <input className="input" type="datetime-local" value={date} onChange={(e) => setDate(e.target.value)} required />
      </label>
      <input className="input" placeholder={t("Location (optional)")} value={location} onChange={(e) => setLocation(e.target.value)} />
      <div className="row">
        <label className="field">{t("Price (IDR)")}
          <input className="input" type="number" min={0} value={price} onChange={(e) => setPrice(e.target.value)} />
        </label>
        <label className="field">{t("Format")}
          <select className="input" value={deck} onChange={(e) => setDeck(e.target.value)}>
            <option value="1">{t("1G — 1 bey (3 parts)")}</option>
            <option value="3">{t("3G — 3 beys (9 parts)")}</option>
            <option value="4">{t("4G — 4 beys (12 parts)")}</option>
            <option value="5">{t("5G — 5 beys (15 parts)")}</option>
          </select>
        </label>
        <label className="field">{t("Status")}
          <select className="input" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="draft">{t("draft")}</option>
            <option value="open">{t("open")}</option>
            <option value="closed">{t("closed")}</option>
          </select>
        </label>
      </div>
      <p className="muted">{t("Format = how many beys each player must register (each bey = Blade + Ratchet + Bit). Events made here are always rated.")}</p>
      <input className="input" placeholder={t("Challonge link (optional)")} value={link} onChange={(e) => setLink(e.target.value)} />
      <p className="muted">{t("No link yet? Leave it empty — create the event now, then add the URL after you build the bracket in the club's community.")}</p>
      {err && <p className="alert alert--err">{err}</p>}
      <button className="btn btn--primary" type="submit">{t("Create event")}</button>
    </form>
  );
}

// R2.8 — edit the fields an admin corrects after creation: name, date, price,
// the Challonge link (the app never creates a tournament, so this may arrive
// later), and the season whose leaderboard the event counts toward. The season
// is locked by the API once results have been synced.
function EventEditForm(props: {
  token: string;
  ev: EventView;
  seasons: Season[];
  onSaved: () => void;
  onCancel: () => void;
}) {
  const { t } = useT();
  const [name, setName] = useState(props.ev.name);
  const [date, setDate] = useState(toLocalDateTime(props.ev.date));
  const [price, setPrice] = useState(String(props.ev.price_idr));
  const [link, setLink] = useState(props.ev.challonge_url || "");
  const [seasonId, setSeasonId] = useState(props.ev.season_id);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setErr("");
    const amount = Number(price);
    if (!name.trim() || !date) { setErr(t("Name and date are required")); return; }
    if (!Number.isFinite(amount) || amount < 0) { setErr(t("Price must be 0 or more")); return; }
    setSaving(true);
    try {
      await updateEvent(props.token, props.ev.id, {
        season_id: seasonId,
        name: name.trim(),
        date: new Date(date).toISOString(),
        price_idr: Math.round(amount),
        // "" clears the link; the service keeps it when the field is omitted.
        challonge_url: link.trim(),
      });
      props.onSaved();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Failed to save event"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="card" style={{ marginTop: 12 }} onSubmit={submit}>
      <h4 className="card-title">{t("Edit event")}</h4>
      <input className="input" placeholder={t("Event name")} value={name} onChange={(e) => setName(e.target.value)} required />
      <label className="field">{t("Date & time")}
        <input className="input" type="datetime-local" value={date} onChange={(e) => setDate(e.target.value)} required />
      </label>
      <div className="row">
        <label className="field">{t("Price (IDR)")}
          <input className="input" type="number" min={0} value={price} onChange={(e) => setPrice(e.target.value)} />
        </label>
        <label className="field">{t("Leaderboard (season)")}
          <select className="input" value={seasonId} onChange={(e) => setSeasonId(e.target.value)}>
            {props.seasons.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </label>
      </div>
      <p className="muted">{t("The season is locked once this event's results have been synced to a leaderboard.")}</p>
      <input className="input" placeholder={t("Challonge link (optional)")} value={link} onChange={(e) => setLink(e.target.value)} />
      <p className="muted">{t("Leave the link empty until the bracket exists in the club's community. Players can register and be verified now; Sync players to bracket stays disabled until a link is set.")}</p>
      {err && <p className="alert alert--err">{err}</p>}
      <div className="row">
        <button className="btn btn--primary" type="submit" disabled={saving}>
          {saving ? t("Saving…") : t("Save event")}
        </button>
        <button className="btn btn--ghost" type="button" onClick={props.onCancel} disabled={saving}>
          {t("Cancel")}
        </button>
      </div>
    </form>
  );
}

// toLocalDateTime turns the API's ISO instant into the value a
// datetime-local input expects, in the admin's own timezone.
function toLocalDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
