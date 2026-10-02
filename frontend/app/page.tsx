"use client";

import { FormEvent, useEffect, useRef, useState } from "react";
import { AdminReview, ParticipantBeyCard } from "@/components/bey";
import {
  AdminRegDetail,
  AdminUser,
  adminRegistrationByProof,
  adminResetPassword,
  adminSyncRatings,
  adminSyncToBracket,
  ApiAuthError,
  changePassword,
  createEvent,
  createSeason,
  EventMatchesResult,
  eventMatches,
  EventView,
  gFormat,
  Leaderboard,
  leaderboard,
  listAllEvents,
  listEvents,
  listSeasons,
  listUsers,
  login,
  MatchPlayer,
  MatchRow,
  me,
  myRegistrations,
  setUserRole,
  register,
  registerForEvent,
  RegistrationView,
  requestPasswordReset,
  Season,
  updateEvent,
  User,
} from "@/lib/api";

type Mode = "register" | "login";
// The leaderboard is the public homepage (D20); the rest need an account.
type Tab = "leaderboard" | "events" | "mine" | "admin";

const STATUS_LABEL: Record<string, string> = {
  draft: "Draft",
  open: "Open",
  closed: "Closed",
  completed: "Completed",
  registered: "Registered",
  submitted: "Photo submitted",
  confirmed: "Confirmed",
  added_to_bracket: "In bracket",
  cancelled: "Cancelled",
};

const STATUS_COLOR: Record<string, string> = {
  draft: "#5c614c",
  open: "#8ac541",
  closed: "#bdd631",
  completed: "#d8ea6e",
  registered: "#6b7060",
  submitted: "#ffb020",
  confirmed: "#8ac541",
  added_to_bracket: "#bdd631",
  cancelled: "#ff4d5e",
};

function fmtDateTime(iso: string) {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

// The code in ?scan=…, put there by scanning a participant's QR at the desk
// (R5.5). Read during render: the query string only exists in the browser, and
// nothing derived from it is drawn before mount, so the server and first client
// render still agree.
function scanCodeFromURL(): string {
  if (typeof window === "undefined") return "";
  return (new URLSearchParams(window.location.search).get("scan") ?? "").trim().toUpperCase();
}

function fmtPrice(n: number) {
  return "Rp " + n.toLocaleString("id-ID");
}

export default function Home() {
  const [mode, setMode] = useState<Mode>("register");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [username, setUsername] = useState("");
  const [token, setToken] = useState<string | null>(null);
  const [account, setAccount] = useState<User | null>(null);
  const [authError, setAuthError] = useState("");
  const [notice, setNotice] = useState("");

  const [tab, setTab] = useState<Tab>("leaderboard");
  const [board, setBoard] = useState<Leaderboard | null>(null);
  const [boardErr, setBoardErr] = useState("");
  const [boardNonce, setBoardNonce] = useState(0);
  const [showAuth, setShowAuth] = useState(false);
  const [showPw, setShowPw] = useState(false);
  const [events, setEvents] = useState<EventView[]>([]);
  const [publicSeason, setPublicSeason] = useState<Season | null>(null);
  const [mine, setMine] = useState<RegistrationView[]>([]);
  const [seasons, setSeasons] = useState<Season[]>([]);
  const [busy, setBusy] = useState(false);
  const [reviewEventId, setReviewEventId] = useState<string | null>(null);
  const [scanCode] = useState(scanCodeFromURL);
  const [scanRegId, setScanRegId] = useState<string | null>(null);
  // The scanned registration, straight from the desk-lookup response, so the
  // admin panel can render it without waiting for the queue + detail round trips.
  const [scanDetail, setScanDetail] = useState<AdminRegDetail | null>(null);
  const [scanDone, setScanDone] = useState(false);
  // The token as it was on first paint. Read during render (browser-only) so the
  // scan can fire before /api/auth/me answers — that call is what used to gate it.
  const [storedToken] = useState(() =>
    typeof window === "undefined" ? "" : (localStorage.getItem("beytenzorg_token") ?? ""),
  );
  const scanKey = useRef("");

  useEffect(() => {
    const t = localStorage.getItem("beytenzorg_token");
    if (!t) return;
    me(t)
      .then((u) => {
        setToken(t);
        setAccount(u);
      })
      .catch(() => localStorage.removeItem("beytenzorg_token"));
  }, []);

  // Refresh data whenever a session exists.
  useEffect(() => {
    if (!token) return;
    const t = token;
    let alive = true;
    async function load() {
      try {
        const pub = await listEvents();
        if (!alive) return;
        setEvents(pub.events);
        setPublicSeason(pub.season);
        const regs = await myRegistrations(t);
        if (!alive) return;
        setMine(regs.registrations);
      } catch (err) {
        if (err instanceof ApiAuthError) handleExpired();
      }
    }
    load();
    return () => {
      alive = false;
    };
  }, [token]);

  // A scanned QR opens that participant's registration for the admin (R5.5):
  // no scrolling the queue to match a username by eye. It reads the token from
  // storage rather than the `token` state, so the lookup starts at once instead
  // of waiting for /api/auth/me — on a desk phone that round trip is the bulk of
  // the delay. The dependency on `token` still re-runs it after a fresh sign-in.
  useEffect(() => {
    if (!scanCode) return;
    let alive = true;
    async function openScanned() {
      const tok = localStorage.getItem("beytenzorg_token") ?? "";
      const key = tok + "|" + scanCode;
      if (!tok || scanKey.current === key) return; // no session yet, or already tried
      scanKey.current = key;
      try {
        const res = await adminRegistrationByProof(tok, scanCode);
        if (!alive) return;
        setScanDetail(res.registration);
        setScanRegId(res.registration.id);
        setReviewEventId(res.registration.event_id);
        setTab("admin");
        setScanDone(true);
        // Drop the code from the URL: a refresh should not re-open it.
        window.history.replaceState(null, "", window.location.pathname);
      } catch (err) {
        if (!alive) return;
        setScanDone(true);
        const msg = err instanceof Error ? err.message : "";
        setNotice(
          msg === "not found" ? `No registration matches code ${scanCode}.` : "Could not open the scanned code.",
        );
      }
    }
    void openScanned();
    return () => {
      alive = false;
    };
  }, [scanCode, token]);

  // The leaderboard is public: it loads with no session at all, so a signed-out
  // visitor gets the standings rather than a login wall (D20).
  useEffect(() => {
    let alive = true;
    leaderboard()
      .then((b) => {
        if (alive) setBoard(b);
      })
      .catch((err) => {
        if (!alive) return;
        // No season at all and an unreachable API both land here; the first is
        // the likely one on a fresh deployment.
        const msg = err instanceof Error ? err.message : "";
        setBoardErr(
          msg === "not found"
            ? "No season yet — the leaderboard opens with the first season."
            : "Could not load the leaderboard.",
        );
      });
    return () => {
      alive = false;
    };
  }, [boardNonce]);

  function handleExpired() {
    localStorage.removeItem("beytenzorg_token");
    setToken(null);
    setAccount(null);
    setTab("leaderboard");
    setNotice("Session expired — please sign in again.");
  }

  async function submitAuth(e: FormEvent) {
    e.preventDefault();
    setAuthError("");
    setNotice("");
    try {
      const res =
        mode === "register"
          ? await register(email, password, username)
          : await login(email, password);
      localStorage.setItem("beytenzorg_token", res.token);
      setToken(res.token);
      setAccount(res.user);
      setShowAuth(false);
      setNotice(mode === "register" ? "Account created ✓" : "Signed in ✓");
    } catch (err) {
      setAuthError(err instanceof Error ? err.message : "Request failed");
    }
  }

  function logout() {
    localStorage.removeItem("beytenzorg_token");
    setToken(null);
    setAccount(null);
    setTab("leaderboard");
    setShowAuth(false); // logging out lands on the public board, not the login form
    setUsername("");
    setEmail("");
    setPassword("");
  }

  async function loadSeasons() {
    if (!token) return;
    try {
      const res = await listSeasons(token);
      setSeasons(res.seasons);
    } catch (err) {
      if (err instanceof ApiAuthError) handleExpired();
      else setNotice(err instanceof Error ? err.message : "Failed to load seasons");
    }
  }

  async function doRegister(eventId: string) {
    if (!token) return;
    setBusy(true);
    setNotice("");
    try {
      const res = await registerForEvent(token, eventId);
      setNotice(res.message);
      const pub = await listEvents();
      setEvents(pub.events);
      const regs = await myRegistrations(token);
      setMine(regs.registrations);
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Registration failed");
    } finally {
      setBusy(false);
    }
  }

  async function changeStatus(eventId: string, status: string) {
    if (!token) return;
    setBusy(true);
    try {
      await updateEvent(token, eventId, { status: status as EventView["status"] });
      if (tab === "admin") {
        await loadAdminEvents();
      } else {
        await refreshEvents();
      }
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Update failed");
    } finally {
      setBusy(false);
    }
  }


  // Signing in is opt-in: the public leaderboard renders without it.
  if (!account && showAuth) {
    return <AuthScreen mode={mode} setMode={setMode} email={email} setEmail={setEmail}
      password={password} setPassword={setPassword} username={username} setUsername={setUsername}
      error={authError} notice={notice} onSubmit={submitAuth} onBack={() => setShowAuth(false)} />;
  }

  const isAdmin = account?.role === "admin";

  return (
    <main style={styles.app}>
      <header style={styles.header}>
        <div style={styles.brand}>
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/btz-badge.png" alt="Beytenzorg" width={44} height={44} style={styles.brandLogo} />
          <span style={styles.brandText}>
            <span style={styles.brandName}>Beytenzorg</span>
            <span style={styles.brandTag}>Beyblade X · battle hub</span>
          </span>
        </div>
        {account ? (
          <div style={styles.userBox}>
            <span style={styles.userName}>
              {account.username} <em style={styles.roleChip}>{account.role}</em>
            </span>
            <button style={styles.linkBtn} onClick={() => setShowPw((v) => !v)}>Change password</button>
            <button style={styles.linkBtn} onClick={logout}>Log out</button>
          </div>
        ) : (
          <div style={styles.userBox}>
            <button style={styles.linkBtn} onClick={() => { setMode("login"); setShowAuth(true); }}>Log in</button>
            <button style={styles.primarySm} onClick={() => { setMode("register"); setShowAuth(true); }}>Create account</button>
          </div>
        )}
      </header>

      {account && showPw && token && (
        <PasswordCard token={token} onClose={() => setShowPw(false)} />
      )}

      <nav style={styles.tabs}>
        <TabBtn active={tab === "leaderboard"} label="Leaderboard" onClick={() => setTab("leaderboard")} />
        {account && <TabBtn active={tab === "events"} label="Events" onClick={() => setTab("events")} />}
        {account && <TabBtn active={tab === "mine"} label="My registrations" onClick={() => setTab("mine")} />}
        {isAdmin && <TabBtn active={tab === "admin"} label="Admin" onClick={() => { setTab("admin"); loadSeasons(); }} />}
      </nav>

      {notice && <p style={styles.notice}>{notice}</p>}
      {scanCode && !scanDone && (token || storedToken) && (
        <p style={styles.opening}>Opening scanned registration…</p>
      )}
      {scanCode && !scanDone && !(token || storedToken) && (
        <p style={styles.notice}>Scanned code {scanCode} — sign in as an admin to open it.</p>
      )}
      {scanCode && account && account.role !== "admin" && (
        <p style={styles.error}>
          Code {scanCode} is a desk scan — it needs an admin account to open.
        </p>
      )}

      {tab === "leaderboard" && (
        <LeaderboardPanel
          board={board}
          error={boardErr}
          username={account?.username}
          signedIn={!!account}
          onRetry={() => { setBoardErr(""); setBoardNonce((n) => n + 1); }}
          onSignIn={() => { setMode("register"); setShowAuth(true); }}
        />
      )}
      {account && tab === "events" && (
        <EventsPanel
          season={publicSeason}
          events={events}
          mine={mine}
          busy={busy}
          token={token!}
          username={account.username}
          onRegister={doRegister}
          onRefresh={refreshEvents}
        />
      )}
      {account && tab === "mine" && (
        <MyPanel registrations={mine} token={token!} onChanged={refreshMine} />
      )}
      {isAdmin && tab === "admin" && (
        <>
          <AdminPanel
            token={token!}
            seasons={seasons}
            events={events}
            username={account.username}
            onSeasonsChanged={() => { loadSeasons(); refreshEvents(); }}
            onStatus={changeStatus}
            onAdminEvents={loadAdminEvents}
            onReview={setReviewEventId}
          />
          {reviewEventId && (
            <AdminReview
              token={token!}
              eventId={reviewEventId}
              initialRegistrationId={scanRegId ?? undefined}
              initialDetail={scanDetail ?? undefined}
              onClose={() => setReviewEventId(null)}
            />
          )}
        </>
      )}
    </main>
  );

  async function refreshEvents() {
    try {
      const pub = await listEvents();
      setEvents(pub.events);
      setPublicSeason(pub.season);
    } catch (err) {
      if (err instanceof ApiAuthError) handleExpired();
    }
  }

  async function loadAdminEvents() {
    if (!token) return;
    try {
      const res = await listAllEvents(token);
      setEvents(res.events);
    } catch (err) {
      if (err instanceof ApiAuthError) handleExpired();
      else setNotice(err instanceof Error ? err.message : "Failed to load events");
    }
  }

  async function refreshMine() {
    if (!token) return;
    try {
      const regs = await myRegistrations(token);
      setMine(regs.registrations);
    } catch (err) {
      if (err instanceof ApiAuthError) handleExpired();
    }
  }
}

/* ---------- auth ---------- */

function AuthScreen(props: {
  mode: Mode;
  setMode: (m: Mode) => void;
  email: string; setEmail: (s: string) => void;
  password: string; setPassword: (s: string) => void;
  username: string; setUsername: (s: string) => void;
  error: string; notice: string; onSubmit: (e: FormEvent) => void;
  onBack?: () => void;
}) {
  const s = props;
  // R1.7 — there is no email service, so "forgot password" records a request
  // that an admin answers with a temporary password.
  const [forgot, setForgot] = useState(false);
  const [forgotMsg, setForgotMsg] = useState("");
  const [forgotErr, setForgotErr] = useState("");
  const [busy, setBusy] = useState(false);

  async function askReset(e: FormEvent) {
    e.preventDefault();
    setForgotErr("");
    setForgotMsg("");
    setBusy(true);
    try {
      const res = await requestPasswordReset(s.email);
      setForgotMsg(res.message);
    } catch (ex) {
      setForgotErr(ex instanceof Error ? ex.message : "Could not send the request");
    } finally {
      setBusy(false);
    }
  }

  return (
    <main style={styles.card}>
      {s.onBack && <button style={styles.linkBtn} onClick={s.onBack}>← Leaderboard</button>}
      <div style={styles.authBrand}>
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src="/btz-badge.png" alt="Beytenzorg" width={72} height={72} style={styles.authLogo} />
        <h1 style={styles.h1}>Beytenzorg</h1>
      </div>
      <p style={{ ...styles.muted, textAlign: "center" }}>Beyblade X registration &amp; check-in</p>

      {forgot ? (
        <form onSubmit={askReset} style={styles.form}>
          <p style={{ ...styles.muted, textAlign: "center" }}>
            Enter your email and an admin will issue you a temporary password.
          </p>
          <input style={styles.input} type="email" placeholder="Email" value={s.email}
            onChange={(e) => s.setEmail(e.target.value)} required />
          {forgotErr && <p style={styles.error}>{forgotErr}</p>}
          {forgotMsg && <p style={styles.notice}>{forgotMsg}</p>}
          <button style={styles.primary} type="submit" disabled={busy}>
            {busy ? "Sending…" : "Send reset request"}
          </button>
          <button type="button" style={styles.ghost}
            onClick={() => { setForgot(false); setForgotMsg(""); setForgotErr(""); }}>
            ← Back to sign in
          </button>
        </form>
      ) : (
        <>
          <div style={styles.seg}>
            <button style={s.mode === "register" ? styles.segActive : styles.segBtn}
              onClick={() => s.setMode("register")}>Register</button>
            <button style={s.mode === "login" ? styles.segActive : styles.segBtn}
              onClick={() => s.setMode("login")}>Log in</button>
          </div>

          <form onSubmit={s.onSubmit} style={styles.form}>
            {s.mode === "register" && (
              <input style={styles.input} placeholder="Username (unique)" value={s.username}
                onChange={(e) => s.setUsername(e.target.value)} required />
            )}
            <input style={styles.input} type="email" placeholder="Email" value={s.email}
              onChange={(e) => s.setEmail(e.target.value)} required />
            <input style={styles.input} type="password" placeholder="Password (8+ chars)" value={s.password}
              onChange={(e) => s.setPassword(e.target.value)} required />
            {s.error && <p style={styles.error}>{s.error}</p>}
            {s.notice && <p style={styles.notice}>{s.notice}</p>}
            <button style={styles.primary} type="submit">
              {s.mode === "register" ? "Create account" : "Sign in"}
            </button>
          </form>
          <button type="button" style={styles.linkBtn} onClick={() => setForgot(true)}>
            Forgot password?
          </button>
        </>
      )}
    </main>
  );
}

// R1.7 — a signed-in player replaces their own password. This is how someone
// who was handed a temporary password by an admin sets one of their own.
function PasswordCard(props: { token: string; onClose: () => void }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setErr("");
    setMsg("");
    setBusy(true);
    try {
      const res = await changePassword(props.token, current, next);
      setMsg(res.message);
      setCurrent("");
      setNext("");
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not change the password");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section style={styles.adminCard}>
      <div style={styles.rowBetween}>
        <h3 style={styles.cardTitle}>Change password</h3>
        <button style={styles.linkBtn} onClick={props.onClose}>Close</button>
      </div>
      <form onSubmit={submit} style={styles.form}>
        <input style={styles.input} type="password" placeholder="Current password" value={current}
          onChange={(e) => setCurrent(e.target.value)} required />
        <input style={styles.input} type="password" placeholder="New password (8+ chars)" value={next}
          onChange={(e) => setNext(e.target.value)} required />
        {err && <p style={styles.error}>{err}</p>}
        {msg && <p style={styles.notice}>{msg}</p>}
        <button style={styles.primarySm} type="submit" disabled={busy}>
          {busy ? "Saving…" : "Update password"}
        </button>
      </form>
    </section>
  );
}

/* ---------- leaderboard (public homepage) ---------- */

// Rank Points, the three percentile bands, and the top 10 highlighted. Public:
// it renders for a visitor with no account at all, whose own row is highlighted
// once they are signed in and calibrated.
function LeaderboardPanel(props: {
  board: Leaderboard | null;
  error: string;
  username?: string;
  signedIn: boolean;
  onRetry: () => void;
  onSignIn: () => void;
}) {
  if (props.error) {
    return (
      <div style={styles.emptyState}>
        <p style={{ ...styles.muted, margin: 0 }}>{props.error}</p>
        <button style={styles.ghost} onClick={props.onRetry}>Try again</button>
      </div>
    );
  }
  if (!props.board) return <p style={styles.empty}>Loading leaderboard…</p>;

  const b = props.board;
  return (
    <>
      <div style={styles.panelHead}>
        <div>
          <h2 style={styles.h2}>{b.season.name}</h2>
          <p style={styles.muted}>
            {b.players} ranked player{b.players === 1 ? "" : "s"} · Rank Points, reset each season
          </p>
        </div>
        {!props.signedIn && (
          <button style={styles.ghost} onClick={props.onSignIn}>Create an account to play</button>
        )}
      </div>

      {b.players === 0 ? (
        <div style={styles.emptyState}>
          <p style={{ ...styles.muted, margin: 0 }}>Nobody is ranked yet.</p>
          <p style={{ ...styles.muted, margin: 0 }}>
            A player appears once they have played 8 rated games — one tournament.
          </p>
        </div>
      ) : (
        b.bands.map((band) => (
          <section key={band.label} style={styles.band}>
            <div style={styles.bandHead}>
              <span style={band.awarded ? styles.bandChipAward : styles.bandChip}>{band.label}</span>
              <span style={styles.bandCount}>{band.players.length}</span>
            </div>
            <ol style={styles.boardList}>
              {band.players.map((p) => {
                const you = props.username === p.username;
                return (
                  <li
                    key={p.user_id}
                    style={{ ...styles.boardRow, ...(p.top10 ? styles.boardRowTop : {}), ...(you ? styles.boardRowYou : {}) }}
                  >
                    <span style={{ ...styles.rank, ...(p.top10 ? styles.rankTop : {}) }}>{p.rank}</span>
                    <span style={styles.boardName}>
                      {p.username}
                      {you && <em style={styles.youChip}>you</em>}
                    </span>
                    <span style={styles.boardRecord}>
                      {p.wins}–{p.losses}{p.draws > 0 ? `–${p.draws}` : ""}
                    </span>
                    <span style={styles.boardRp}>{p.rating}</span>
                  </li>
                );
              })}
            </ol>
          </section>
        ))
      )}
    </>
  );
}

/* ---------- events ---------- */

function EventsPanel(props: {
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
      <div style={styles.panelHead}>
        <h2 style={styles.h2}>
          Events {props.season ? <span style={styles.muted}>· {props.season.name}</span> : null}
        </h2>
        <button style={styles.ghost} onClick={props.onRefresh}>Refresh</button>
      </div>
      {props.events.length === 0 ? (
        <p style={styles.empty}>No events open yet. Check back soon.</p>
      ) : (
        <div style={styles.cardGrid}>
          {props.events.map((ev) => {
            const open = ev.status === "open";
            const mineHere = props.mine.find((r) => r.event.id === ev.id);
            const isViewing = ev.id === viewingId;
            return (
              <article key={ev.id} style={styles.eventCard}>
                <div style={styles.rowBetween}>
                  <h3 style={styles.cardTitle}>{ev.name}</h3>
                  <span style={{ ...styles.statusPill, background: STATUS_COLOR[ev.status] }}>{STATUS_LABEL[ev.status]}</span>
                </div>
                <p style={styles.muted}>{fmtDateTime(ev.date)}</p>
                <p style={styles.muted}>
                  {ev.location || "TBA"} · <strong>{gFormat(ev.deck_size)}</strong>
                  {ev.is_rated ? " · rated" : " · friendly"}
                </p>
                <p style={styles.price}>{ev.price_idr > 0 ? fmtPrice(ev.price_idr) : "Free"}</p>
                {ev.challonge_url && (
                  <div style={styles.rowWrap}>
                    <a style={styles.link} href={ev.challonge_url} target="_blank" rel="noreferrer">Bracket ↗</a>
                    <button style={styles.miniBtn}
                      onClick={() => setViewingId(isViewing ? null : ev.id)}>
                      {isViewing ? "Hide matches" : "View matches"}
                    </button>
                  </div>
                )}
                <div style={styles.cardFoot}>
                  {mineHere ? (
                    <span style={styles.muted}>You are registered · {STATUS_LABEL[mineHere.status]}</span>
                  ) : open ? (
                    <button style={styles.primary} disabled={props.busy}
                      onClick={() => props.onRegister(ev.id)}>Register</button>
                  ) : (
                    <span style={styles.muted}>Registration closed</span>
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

function EventMatchesPanel(props: { token: string; ev: EventView; username: string; onClose: () => void }) {
  const [res, setRes] = useState<EventMatchesResult | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  // Same shape as the loader above: an inner async fn so no state is set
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
    <section style={styles.matchesPanel}>
      <div style={styles.panelHead}>
        <h2 style={styles.h2}>
          Matches · {props.ev.name}
          {res ? (
            <span style={styles.muted}>
              {" "}· {group.length} group match{group.length === 1 ? "" : "es"}
              {bracket.length > 0 ? ` · ${bracket.length} final match${bracket.length === 1 ? "" : "es"}` : ""}
            </span>
          ) : null}
        </h2>
        <div style={styles.rowWrap}>
          {res?.bracket_url ? (
            <a style={styles.link} href={res.bracket_url} target="_blank" rel="noreferrer">Full bracket ↗</a>
          ) : null}
          <button style={styles.ghost} onClick={props.onClose}>Close</button>
        </div>
      </div>

      {loading && <p style={styles.muted}>Loading matches…</p>}

      {!loading && error && (
        <p style={styles.error}>Could not load matches: {error}</p>
      )}

      {!loading && !error && (!res || res.matches.length === 0) && (
        <p style={styles.empty}>No matches have been played on this bracket yet.</p>
      )}

      {!loading && !error && res && res.matches.length > 0 && (
        <>
          <p style={styles.matchLegend}>
            <span style={styles.winMark}>✓</span>
            <span>winner</span>
            <span style={styles.matchYouLegend}>name</span>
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
      <h3 style={{ ...styles.cardTitle, margin: "0 0 8px" }}>
        {props.title} <span style={styles.muted}>· {props.subtitle}</span>
      </h3>
      <div style={styles.matchList}>
        {props.rows.map((m) => (
          <MatchRowView key={m.id} m={m} username={props.username} />
        ))}
      </div>
    </div>
  );
}

function MatchRowView({ m, username }: { m: MatchRow; username: string }) {
  const done = m.state === "complete";
  const p1Win = done && m.winner === "player1";
  const p2Win = done && m.winner === "player2";
  return (
    <div style={styles.matchRow}>
      <PlayerSideCell p={m.player1} win={p1Win} dim={done && p2Win} username={username} align="left" />
      <span style={styles.matchScore}>
        {done ? (m.scores || "win") : <em style={styles.matchState}>{m.state || "pending"}</em>}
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
    return <span style={styles.matchName}>—</span>;
  }
  const isYou = !!username && p.name.trim().toLowerCase() === username.trim().toLowerCase();
  return (
    <span style={{ ...styles.matchSide, justifyContent: align === "left" ? "flex-start" : "flex-end" }}>
      <span
        style={{
          ...styles.matchName,
          ...(dim ? styles.matchDim : null),
          ...(win ? styles.matchWinName : null),
          ...(isYou ? styles.matchYou : null),
        }}
      >
        {p.name}
      </span>
      {win && <span style={styles.winMark}>✓</span>}
    </span>
  );
}

/* ---------- my registrations (R4: upload bey photo + parts) ---------- */

function MyPanel(props: {
  registrations: RegistrationView[];
  token: string;
  onChanged: () => Promise<void>;
}) {
  if (props.registrations.length === 0) {
    return (
      <section>
        <h2 style={styles.h2}>My registrations</h2>
        <p style={styles.empty}>You haven&apos;t registered for any event yet.</p>
      </section>
    );
  }
  return (
    <section>
      <h2 style={styles.h2}>My registrations</h2>
      <div style={styles.cardGrid}>
        {props.registrations.map((r) => (
          <ParticipantBeyCard
            key={r.id}
            reg={r}
            token={props.token}
            onChanged={props.onChanged}
          />
        ))}
      </div>
    </section>
  );
}

/* ---------- admin ---------- */

function AdminPanel(props: {
  token: string;
  seasons: Season[];
  events: EventView[];
  username: string;
  onSeasonsChanged: () => void;
  onStatus: (id: string, status: string) => void;
  onAdminEvents: () => void;
  onReview: (eventId: string) => void;
}) {
  const [syncing, setSyncing] = useState<string | null>(null);
  const [syncMsg, setSyncMsg] = useState<{ id: string; text: string; ok: boolean; bracketUrl?: string } | null>(null);
  const [ratingMsg, setRatingMsg] = useState<{ id: string; text: string; ok: boolean } | null>(null);
  const [viewingMatchesId, setViewingMatchesId] = useState<string | null>(null);

  // R10: fold the bracket's finished matches into the season's Rank Points.
  // Idempotent, so the button doubles as the "did everything land?" repair.
  async function syncRatings(evId: string) {
    setSyncing(evId);
    setRatingMsg(null);
    try {
      const res = await adminSyncRatings(props.token, evId);
      setRatingMsg({ id: evId, text: res.message, ok: true });
    } catch (ex) {
      setRatingMsg({ id: evId, text: ex instanceof Error ? ex.message : "Rating sync failed", ok: false });
    } finally {
      setSyncing(null);
    }
  }

  // Event-card Challonge action: create the event's two-stage bracket (groups →
  // double elim) when it has none yet, then add every CONFIRMED participant to
  // it (idempotent).
  async function syncBracket(evId: string) {
    setSyncing(evId);
    setSyncMsg(null);
    try {
      const res = await adminSyncToBracket(props.token, evId);
      setSyncMsg({ id: evId, text: res.message, ok: true, bracketUrl: res.bracket_url });
      props.onAdminEvents(); // refresh so the card shows the new bracket link
    } catch (ex) {
      setSyncMsg({ id: evId, text: ex instanceof Error ? ex.message : "Challonge sync failed", ok: false });
    } finally {
      setSyncing(null);
    }
  }

  return (
    <section>
      <h2 style={styles.h2}>Admin</h2>
      <div style={styles.cardGrid}>
        <SeasonForm token={props.token} seasons={props.seasons} onChanged={props.onSeasonsChanged} />
        <EventForm token={props.token} seasons={props.seasons} onCreated={props.onSeasonsChanged} />
        <UsersCard token={props.token} />
      </div>

      <h2 style={styles.h2}>All events</h2>
      <button style={styles.ghost} onClick={props.onAdminEvents}>Load all events</button>
      <div style={styles.cardGrid}>
        {props.events.map((ev) => (
          <article key={ev.id} style={styles.eventCard}>
            <div style={styles.rowBetween}>
              <h3 style={styles.cardTitle}>{ev.name}</h3>
              <span style={{ ...styles.statusPill, background: STATUS_COLOR[ev.status] }}>{STATUS_LABEL[ev.status]}</span>
            </div>
            <p style={styles.muted}>{fmtDateTime(ev.date)} · {fmtPrice(ev.price_idr)} · {gFormat(ev.deck_size)}</p>
            <p style={styles.muted}>Season: {ev.season_name || ev.season_id}</p>
            {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
              <a style={styles.link}
                href={(syncMsg?.id === ev.id && syncMsg.bracketUrl) || ev.challonge_url || undefined}
                target="_blank" rel="noreferrer">
                Challonge bracket ↗
              </a>
            )}
            <div style={styles.rowWrap}>
              {["draft", "open", "closed", "completed"].map((st) => (
                <button key={st} style={styles.miniBtn}
                  disabled={ev.status === st}
                  onClick={() => props.onStatus(ev.id, st)}>
                  {STATUS_LABEL[st]}
                </button>
              ))}
              <button style={styles.miniBtn}
                onClick={() => props.onReview(ev.id)}>
                Review registrations
              </button>
              {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
                <button style={styles.miniBtn}
                  onClick={() => setViewingMatchesId(viewingMatchesId === ev.id ? null : ev.id)}>
                  {viewingMatchesId === ev.id ? "Hide matches" : "View matches"}
                </button>
              )}
              <button style={styles.miniBtn}
                title="Creates the event's two-stage Challonge bracket (groups → double elim) if it doesn't exist yet, then adds every confirmed participant."
                disabled={syncing === ev.id}
                onClick={() => syncBracket(ev.id)}>
                {syncing === ev.id ? "Syncing…" : "Create bracket + add confirmed"}
              </button>
              {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
                <button style={styles.miniBtn}
                  title="Reads the bracket's finished matches and applies any new ones to the season's Rank Points. Safe to press again."
                  disabled={syncing === ev.id}
                  onClick={() => syncRatings(ev.id)}>
                  {syncing === ev.id ? "Syncing…" : "Sync results → RP"}
                </button>
              )}
            </div>
            {syncMsg?.id === ev.id && (
              <p style={syncMsg.ok ? styles.notice : styles.error}>{syncMsg.text}</p>
            )}
            {ratingMsg?.id === ev.id && (
              <p style={ratingMsg.ok ? styles.notice : styles.error}>{ratingMsg.text}</p>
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

// R1.6 — an existing admin grants the admin role in-app, so the league is never
// owned by whoever registered first.
function UsersCard(props: { token: string }) {
  const [users, setUsers] = useState<AdminUser[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  // R1.7 — the temporary password, shown once for the admin to hand over.
  const [temp, setTemp] = useState<{ username: string; password: string } | null>(null);

  useEffect(() => {
    let alive = true;
    listUsers(props.token)
      .then((res) => { if (alive) setUsers(res.users); })
      .catch((ex) => { if (alive) setErr(ex instanceof Error ? ex.message : "Could not load users"); });
    return () => { alive = false; };
  }, [props.token]);

  async function toggle(u: AdminUser) {
    setBusy(u.id);
    setErr("");
    setMsg("");
    const next = u.role === "admin" ? "participant" : "admin";
    try {
      const res = await setUserRole(props.token, u.id, next);
      setUsers((prev) => prev?.map((x) => (x.id === u.id ? res.user : x)) ?? null);
      setMsg(res.message);
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not change the role");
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
      setUsers((prev) => prev?.map((x) => (x.id === u.id ? res.user : x)) ?? null);
      setMsg(res.message);
      setTemp({ username: res.user.username, password: res.password });
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not reset the password");
    } finally {
      setBusy(null);
    }
  }

  return (
    <section style={styles.adminCard}>
      <h3 style={styles.cardTitle}>Admins</h3>
      <p style={styles.muted}>
        Promote a participant here. They sign in again and see the admin tab.
        If someone is locked out, issue them a temporary password.
      </p>
      {users === null ? (
        err ? <p style={styles.error}>{err}</p> : <p style={styles.muted}>Loading users…</p>
      ) : (
        <div style={styles.boardList}>
          {users.map((u) => (
            <div key={u.id} style={styles.userRow}>
              <span style={styles.userWho}>
                <span style={styles.boardName}>
                  {u.username}
                  <em style={styles.roleChip}>{u.role}</em>
                  {u.password_reset_requested && <em style={styles.resetChip}>wants reset</em>}
                </span>
                <span style={styles.boardRecord}>{u.email}</span>
              </span>
              <span style={styles.rowActions}>
                <button style={styles.miniBtn} disabled={busy === u.id} onClick={() => reset(u)}>
                  {busy === u.id ? "Working…" : "Reset password"}
                </button>
                <button style={styles.miniBtn} disabled={busy === u.id} onClick={() => toggle(u)}>
                  {busy === u.id ? "Working…" : u.role === "admin" ? "Make participant" : "Make admin"}
                </button>
              </span>
            </div>
          ))}
        </div>
      )}
      {temp && (
        <p style={styles.tempPw}>
          Temporary password for <strong>{temp.username}</strong>:{" "}
          <code style={styles.tempCode}>{temp.password}</code>
          <br />
          <span style={styles.muted}>Shown once — pass it on; they change it after signing in.</span>
        </p>
      )}
      {msg && <p style={styles.notice}>{msg}</p>}
      {users !== null && err && <p style={styles.error}>{err}</p>}
    </section>
  );
}

function SeasonForm(props: { token: string; seasons: Season[]; onChanged: () => void }) {
  const [name, setName] = useState("");
  const [start, setStart] = useState("");
  const [end, setEnd] = useState("");
  const [err, setErr] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setErr("");
    if (!start || !end || end <= start) { setErr("End date must be after start date"); return; }
    try {
      await createSeason(props.token, {
        name,
        starts_at: new Date(start + "T00:00:00").toISOString(),
        ends_at: new Date(end + "T00:00:00").toISOString(),
      });
      setName(""); setStart(""); setEnd("");
      props.onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Failed to create season");
    }
  }

  return (
    <form style={styles.adminCard} onSubmit={submit}>
      <h3 style={styles.cardTitle}>New season</h3>
      <p style={styles.muted}>Existing: {props.seasons.map((s) => s.name).join(", ") || "none"}</p>
      <input style={styles.input} placeholder="Name e.g. 2026-1" value={name} onChange={(e) => setName(e.target.value)} required />
      <label style={styles.label}>Start <input style={styles.input} type="date" value={start} onChange={(e) => setStart(e.target.value)} required /></label>
      <label style={styles.label}>End <input style={styles.input} type="date" value={end} onChange={(e) => setEnd(e.target.value)} required /></label>
      {err && <p style={styles.error}>{err}</p>}
      <button style={styles.primary} type="submit">Create season</button>
    </form>
  );
}

function EventForm(props: { token: string; seasons: Season[]; onCreated: () => void }) {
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
    if (!seasonId || !name || !date) { setErr("Season, name and date are required"); return; }
    if (!Number.isInteger(deckSize) || deckSize < 1) { setErr("Format must be 1G or more (1G = 1 bey, 3G = 3 beys…)"); return; }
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
      setErr(ex instanceof Error ? ex.message : "Failed to create event");
    }
  }

  return (
    <form style={styles.adminCard} onSubmit={submit}>
      <h3 style={styles.cardTitle}>New event</h3>
      <select style={styles.input} value={seasonId} onChange={(e) => setSeasonId(e.target.value)} required>
        <option value="">Season…</option>
        {props.seasons.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
      </select>
      <input style={styles.input} placeholder="Event name" value={name} onChange={(e) => setName(e.target.value)} required />
      <label style={styles.label}>Date &amp; time
        <input style={styles.input} type="datetime-local" value={date} onChange={(e) => setDate(e.target.value)} required />
      </label>
      <input style={styles.input} placeholder="Location (optional)" value={location} onChange={(e) => setLocation(e.target.value)} />
      <div style={styles.rowWrap}>
        <label style={styles.label}>Price (IDR)
          <input style={styles.input} type="number" min={0} value={price} onChange={(e) => setPrice(e.target.value)} />
        </label>
        <label style={styles.label}>Format
          <select style={styles.input} value={deck} onChange={(e) => setDeck(e.target.value)}>
            <option value="1">1G — 1 bey (3 parts)</option>
            <option value="3">3G — 3 beys (9 parts)</option>
            <option value="4">4G — 4 beys (12 parts)</option>
            <option value="5">5G — 5 beys (15 parts)</option>
          </select>
        </label>
        <label style={styles.label}>Status
          <select style={styles.input} value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="draft">draft</option>
            <option value="open">open</option>
            <option value="closed">closed</option>
          </select>
        </label>
      </div>
      <p style={styles.muted}>Format = how many beys each player must register (each bey = Blade + Ratchet + Bit). Events made here are always rated.</p>
      <input style={styles.input} placeholder="Challonge link (optional)" value={link} onChange={(e) => setLink(e.target.value)} />
      {err && <p style={styles.error}>{err}</p>}
      <button style={styles.primary} type="submit">Create event</button>
    </form>
  );
}

/* ---------- primitives ---------- */

function TabBtn(props: { active: boolean; label: string; onClick: () => void }) {
  return (
    <button style={props.active ? styles.tabActive : styles.tab} onClick={props.onClick}>{props.label}</button>
  );
}

const styles: Record<string, React.CSSProperties> = {
  app: { maxWidth: 960, margin: "0 auto", padding: "18px 16px 56px", fontFamily: "var(--font-geist-sans), system-ui, sans-serif" },
  header: { display: "flex", justifyContent: "space-between", alignItems: "center", padding: "8px 0 10px", flexWrap: "wrap", gap: 10 },
  brand: { display: "flex", alignItems: "center", gap: 11 },
  brandLogo: {
    width: 44, height: 44, display: "block", flexShrink: 0,
    filter: "drop-shadow(0 0 12px rgba(189, 214, 49, 0.28))",
  },
  brandText: { display: "flex", flexDirection: "column", lineHeight: 1.15 },
  brandName: { fontSize: 19, fontWeight: 800, letterSpacing: "0.2px" },
  brandTag: { color: "var(--lime)", fontSize: 10.5, letterSpacing: "2px", textTransform: "uppercase", marginTop: 2, fontWeight: 700 },
  userBox: { display: "flex", alignItems: "center", gap: 10, flexWrap: "wrap" },
  userName: { fontSize: 14, display: "flex", alignItems: "center", gap: 6 },
  roleChip: {
    background: "var(--lime-soft)", color: "var(--brand-bright)",
    border: "1px solid rgba(189,214,49,0.42)",
    fontStyle: "normal", fontSize: 11, fontWeight: 700,
    padding: "2px 8px", borderRadius: 999, textTransform: "capitalize",
  },
  resetChip: {
    background: "rgba(255,176,32,0.14)", color: "var(--warn)",
    border: "1px solid rgba(255,176,32,0.45)",
    fontStyle: "normal", fontSize: 11, fontWeight: 700,
    padding: "2px 8px", borderRadius: 999,
  },
  rowActions: { display: "flex", gap: 8, flexWrap: "wrap", justifyContent: "flex-end" },
  tempPw: {
    fontSize: 13, margin: "10px 0 0", background: "var(--lime-soft)",
    border: "1px dashed var(--brand)", borderRadius: 10, padding: "10px 12px", lineHeight: 1.7,
  },
  tempCode: {
    fontFamily: "var(--font-geist-mono), monospace", fontSize: 15, fontWeight: 700,
    color: "var(--fg)", letterSpacing: 1,
  },
  linkBtn: { background: "none", border: "none", color: "var(--brand)", cursor: "pointer", fontSize: 14 },
  tabs: { display: "flex", gap: 8, margin: "10px 0 20px", flexWrap: "wrap" },
  tab: {
    padding: "9px 18px", borderRadius: 999, border: "1px solid var(--border-strong)",
    background: "transparent", color: "var(--muted)", cursor: "pointer",
    fontSize: 14, fontWeight: 600,
  },
  tabActive: {
    padding: "9px 18px", borderRadius: 999, border: "1px solid transparent",
    background: "var(--brand-grad)", color: "var(--on-brand)", cursor: "pointer",
    fontSize: 14, fontWeight: 700, boxShadow: "var(--glow-brand)",
  },
  card: {
    maxWidth: 420, margin: "6vh auto", padding: 32, border: "1px solid var(--border)",
    background: "var(--surface)", borderRadius: 18, boxShadow: "var(--shadow)",
  },
  h1: { margin: 0, fontSize: 26, letterSpacing: "-0.4px" },
  h2: { fontSize: 19, margin: "6px 0", letterSpacing: "-0.2px" },
  muted: { color: "var(--muted)", fontSize: 13, margin: "2px 0" },
  seg: { display: "flex", gap: 8, margin: "18px 0" },
  segBtn: {
    flex: 1, padding: 9, borderRadius: 999, border: "1px solid var(--border-strong)",
    background: "transparent", color: "var(--muted)", cursor: "pointer", fontWeight: 600,
  },
  segActive: {
    flex: 1, padding: 9, borderRadius: 999, border: "1px solid transparent",
    background: "var(--brand-grad)", color: "var(--on-brand)", cursor: "pointer", fontWeight: 700,
  },
  form: { display: "flex", flexDirection: "column", gap: 12 },
  input: {
    padding: 11, border: "1px solid var(--border-strong)", borderRadius: 10, fontSize: 14,
    background: "var(--surface-soft)", color: "var(--fg)", width: "100%",
  },
  label: { fontSize: 13, color: "var(--muted)", display: "flex", flexDirection: "column", gap: 6, flex: 1, fontWeight: 600 },
  check: { fontSize: 13, display: "flex", alignItems: "center", gap: 6, color: "var(--fg)" },
  primary: {
    padding: 11, borderRadius: 10, border: 0, background: "var(--brand-grad)",
    color: "var(--on-brand)", fontSize: 14, fontWeight: 700, cursor: "pointer",
  },
  ghost: {
    padding: "7px 14px", borderRadius: 9, border: "1px solid var(--border-strong)",
    background: "transparent", color: "var(--fg)", cursor: "pointer", fontSize: 13,
  },
  miniBtn: {
    padding: "4px 10px", borderRadius: 7, border: "1px solid var(--border-strong)",
    background: "transparent", color: "var(--muted)", cursor: "pointer", fontSize: 12,
  },
  authBrand: { display: "flex", alignItems: "center", justifyContent: "center", gap: 12, marginBottom: 4 },
  authLogo: { width: 72, height: 72, display: "block", filter: "drop-shadow(0 0 16px rgba(189, 214, 49, 0.3))" },
  error: { color: "var(--danger)", fontSize: 13, margin: 0, background: "var(--danger-soft)", padding: "8px 10px", borderRadius: 8 },
  notice: { color: "var(--ok)", fontSize: 13, margin: "6px 0", background: "var(--ok-soft)", padding: "8px 10px", borderRadius: 8 },
  opening: { color: "var(--brand)", fontSize: 13, margin: "6px 0", background: "var(--lime-soft)", padding: "8px 10px", borderRadius: 8, fontWeight: 600 },
  panelHead: { display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10, flexWrap: "wrap", gap: 8 },
  cardGrid: { display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(270px, 1fr))", gap: 14 },
  eventCard: {
    border: "1px solid var(--border)", background: "var(--surface)", borderRadius: 14, padding: 16,
    display: "flex", flexDirection: "column", gap: 8, boxShadow: "var(--shadow)",
  },
  adminCard: {
    border: "1px solid var(--border)", background: "var(--surface)", borderRadius: 14, padding: 16,
    display: "flex", flexDirection: "column", gap: 8,
  },
  rowBetween: { display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8 },
  rowWrap: { display: "flex", gap: 8, flexWrap: "wrap", alignItems: "flex-end" },
  cardTitle: { fontSize: 16, margin: 0, fontWeight: 700 },
  statusPill: {
    color: "#fff", fontSize: 11, fontWeight: 700, padding: "2px 9px", borderRadius: 999,
    whiteSpace: "nowrap",
  },
  price: { fontWeight: 800, fontSize: 15, margin: 0, color: "var(--brand-bright)" },
  link: { color: "var(--brand)", fontSize: 13, fontWeight: 600 },
  cardFoot: { marginTop: "auto", paddingTop: 6 },
  empty: { color: "var(--muted)", fontSize: 14 },
  matchesPanel: {
    marginTop: 18, border: "1px solid var(--border)", background: "var(--surface)",
    borderRadius: 14, padding: 16, boxShadow: "var(--shadow)",
  },
  matchLegend: {
    display: "flex", alignItems: "center", gap: 7, flexWrap: "wrap",
    color: "var(--muted)", fontSize: 11, margin: "2px 0 10px",
  },
  matchList: {
    display: "flex", flexDirection: "column", gap: 4,
    background: "var(--surface-soft)", border: "1px solid var(--border)",
    borderRadius: 10, padding: 8,
  },
  matchRow: {
    display: "grid", gridTemplateColumns: "1fr auto 1fr", alignItems: "center", gap: 8,
    padding: "5px 8px", borderRadius: 8,
  },
  matchSide: {
    display: "inline-flex", alignItems: "center", gap: 6, minWidth: 0,
  },
  matchName: {
    fontSize: 13, fontWeight: 600, color: "var(--fg)", minWidth: 0,
    overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap",
  },
  matchDim: { color: "var(--muted)", fontWeight: 500 },
  matchWinName: { color: "var(--fg)", fontWeight: 800 },
  // The single mark: a lime ✓ for the winner.
  winMark: { flexShrink: 0, color: "var(--lime)", fontWeight: 900, fontSize: 13 },
  // The single highlight colour: the signed-in user's own name.
  matchYou: {
    background: "rgba(189,214,49,0.16)", color: "var(--lime)",
    fontWeight: 800, padding: "1px 7px", borderRadius: 999,
  },
  matchYouLegend: {
    background: "rgba(189,214,49,0.16)", color: "var(--lime)",
    fontWeight: 800, padding: "1px 7px", borderRadius: 999, fontSize: 11,
  },
  matchScore: {
    minWidth: 52, textAlign: "center", fontSize: 12, fontWeight: 700,
    color: "var(--brand-bright)", background: "rgba(189,214,49,0.13)",
    padding: "2px 8px", borderRadius: 999, whiteSpace: "nowrap",
  },
  matchState: {
    color: "var(--muted)", fontWeight: 600, textTransform: "capitalize",
    fontStyle: "normal", fontSize: 11,
  },
  userRow: {
    display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10,
    background: "var(--surface-soft)", border: "1px solid var(--border)",
    borderRadius: 10, padding: "8px 10px",
  },
  userWho: { display: "flex", flexDirection: "column", gap: 2, minWidth: 0 },
  proofBox: {
    border: "1px dashed var(--ok)", background: "var(--ok-soft)", borderRadius: 12,
    padding: 12, textAlign: "center", marginTop: 6,
  },
  proofCode: { fontSize: 26, fontWeight: 800, letterSpacing: 3, color: "var(--ok)", fontFamily: "var(--font-geist-mono), monospace" },

  // --- leaderboard ---
  primarySm: {
    padding: "8px 16px", borderRadius: 10, border: 0, background: "var(--brand-grad)",
    color: "var(--on-brand)", fontSize: 13, fontWeight: 700, cursor: "pointer",
  },
  band: { marginBottom: 16 },
  bandHead: { display: "flex", alignItems: "center", gap: 8, margin: "16px 0 6px" },
  bandChip: {
    fontSize: 11, fontWeight: 800, letterSpacing: "0.6px", textTransform: "uppercase",
    padding: "3px 10px", borderRadius: 999, border: "1px solid var(--border-strong)",
    background: "var(--surface-soft)", color: "var(--muted)",
  },
  bandChipAward: {
    fontSize: 11, fontWeight: 800, letterSpacing: "0.6px", textTransform: "uppercase",
    padding: "3px 10px", borderRadius: 999, border: "1px solid transparent",
    background: "var(--brand-grad)", color: "var(--on-brand)",
  },
  bandCount: { color: "var(--muted)", fontSize: 12, fontWeight: 600 },
  boardList: { listStyle: "none", margin: 0, padding: 0, display: "flex", flexDirection: "column", gap: 2 },
  boardRow: {
    display: "grid", gridTemplateColumns: "38px 1fr auto 64px", alignItems: "center", gap: 10,
    padding: "7px 10px", borderRadius: 9, border: "1px solid transparent",
  },
  boardRowTop: { background: "rgba(189,214,49,0.07)", border: "1px solid rgba(189,214,49,0.22)" },
  boardRowYou: { background: "rgba(189,214,49,0.16)", border: "1px solid rgba(189,214,49,0.45)" },
  rank: { color: "var(--muted)", fontSize: 13, fontWeight: 700, fontVariantNumeric: "tabular-nums" },
  rankTop: { color: "var(--lime)" },
  boardName: { fontSize: 14, fontWeight: 700, display: "flex", alignItems: "center", gap: 6, minWidth: 0 },
  boardRecord: { color: "var(--muted)", fontSize: 12, fontWeight: 600, fontVariantNumeric: "tabular-nums" },
  boardRp: {
    textAlign: "right", fontSize: 15, fontWeight: 800,
    color: "var(--brand-bright)", fontVariantNumeric: "tabular-nums",
  },
  youChip: {
    fontStyle: "normal", fontSize: 10, fontWeight: 800, letterSpacing: "0.5px", textTransform: "uppercase",
    background: "var(--lime)", color: "#10160a", padding: "1px 6px", borderRadius: 999,
  },
  emptyState: {
    border: "1px dashed var(--border-strong)", borderRadius: 14, padding: 22,
    display: "flex", flexDirection: "column", alignItems: "center", gap: 8, textAlign: "center",
  },
};
