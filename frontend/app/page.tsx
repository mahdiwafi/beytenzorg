"use client";

import { FormEvent, useEffect, useRef, useState, useSyncExternalStore } from "react";
import dynamic from "next/dynamic";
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

// The deck/review screens pull in the QR renderer and are only ever shown to a
// signed-in player or an admin, so they are split out of the first-load bundle:
// an anonymous visitor (and the desk-scan shell) hydrates without them.
const ParticipantBeyCard = dynamic(
  () => import("@/components/bey").then((m) => m.ParticipantBeyCard),
  { ssr: false },
);
const AdminReview = dynamic(
  () => import("@/components/bey").then((m) => m.AdminReview),
  { ssr: false },
);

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
// (R5.5). Browser-only, so it is read through useBrowserValue below.
function scanCodeFromURL(): string {
  if (typeof window === "undefined") return "";
  return (new URLSearchParams(window.location.search).get("scan") ?? "").trim().toUpperCase();
}

function readStoredToken(): string {
  if (typeof window === "undefined") return "";
  return localStorage.getItem("beytenzorg_token") ?? "";
}

// Read a browser-only value without breaking hydration: the server snapshot is
// always "", and React swaps in the real value after hydrating. The subscribe
// fn is a no-op — these values do not change during a session.
function useBrowserValue(read: () => string): string {
  return useSyncExternalStore(
    () => () => {},
    read,
    () => "",
  );
}

// How long the desk scan waits before giving up. The lookup itself is a couple
// of hundred ms when warm, so anything near this is a dead venue connection:
// better a clear message than an "Opening…" spinner that never ends.
const SCAN_TIMEOUT_MS = 25000;

// The prefetch app/layout.tsx started while the HTML was parsing (see
// SCAN_PREFETCH there). Consumed once, and only for the code it was made for.
type ScanPrefetch = { code: string; promise: Promise<{ registration: AdminRegDetail }> };

function takeScanPrefetch(code: string): Promise<{ registration: AdminRegDetail }> | null {
  if (typeof window === "undefined") return null;
  const w = window as unknown as { __btzScan?: ScanPrefetch };
  if (w.__btzScan && w.__btzScan.code === code) {
    const promise = w.__btzScan.promise;
    w.__btzScan = undefined;
    return promise;
  }
  return null;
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
  // Browser-only values (the ?scan= code, the stored token), read through
  // useSyncExternalStore so the hydration render uses the server snapshot ("")
  // and matches the server HTML. useState(readFn) would instead mismatch and
  // make React throw away and re-render the tree.
  const scanCode = useBrowserValue(scanCodeFromURL);
  const storedToken = useBrowserValue(readStoredToken);
  const [scanRegId, setScanRegId] = useState<string | null>(null);
  // The scanned registration, straight from the desk-lookup response, so the
  // admin panel can render it without waiting for the queue + detail round trips.
  const [scanDetail, setScanDetail] = useState<AdminRegDetail | null>(null);
  const [scanDone, setScanDone] = useState(false);
  const scanKey = useRef("");
  // True from mount until real unmount. Ref-lifetime, not effect-lifetime: the
  // scan effect re-runs when the token arrives, and that must not cancel a
  // lookup that is already in flight (see the effect below).
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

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
  // no scrolling the queue to match a username by eye.
  useEffect(() => {
    if (!scanCode) return;
    // Read the token from storage rather than the `token` state so the lookup
    // can start before /api/auth/me answers — that call used to gate it.
    const tok = typeof window === "undefined" ? "" : (localStorage.getItem("beytenzorg_token") ?? "");
    const key = tok + "|" + scanCode;
    if (!tok || scanKey.current === key) return; // no session yet, or already started
    scanKey.current = key;

    // The layout's inline script may already have this request in flight
    // (started while the bundle was still downloading); use it if so.
    const prefetched = takeScanPrefetch(scanCode);
    let timer: ReturnType<typeof setTimeout> | undefined;

    // No per-run "alive" flag here. `token` is a dependency, so this effect
    // re-runs when /api/auth/me lands; a per-run flag would then discard the
    // in-flight result while scanKey.current blocks a retry, leaving the desk
    // scan stuck on "Opening…" forever. Only a real unmount cancels now, and a
    // timeout turns a dead connection into a message instead of a hang.
    Promise.race([
      prefetched ?? adminRegistrationByProof(tok, scanCode),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error("timeout")), SCAN_TIMEOUT_MS);
      }),
    ])
      .then((res) => {
        if (!mounted.current) return;
        setScanDetail(res.registration);
        setScanRegId(res.registration.id);
        setReviewEventId(res.registration.event_id);
        setTab("admin");
        setScanDone(true);
        // Drop the code from the URL: a refresh should not re-open it.
        window.history.replaceState(null, "", window.location.pathname);
      })
      .catch((err) => {
        if (!mounted.current) return;
        setScanDone(true);
        const msg = err instanceof Error ? err.message : "";
        setNotice(
          msg === "not found"
            ? `No registration matches code ${scanCode}.`
            : msg === "timeout"
              ? "The desk lookup timed out — check the connection and scan again."
              : "Could not open the scanned code.",
        );
      })
      .finally(() => clearTimeout(timer));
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
    <main className="app">
      <div className="topbar">
        <header className="header">
          <div className="brand">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img src="/btz-badge.png" alt="Beytenzorg" width={42} height={42} className="brand-logo" />
            <span className="brand-text">
              <span className="brand-name">Beytenzorg</span>
              <span className="brand-tag">Beyblade X · battle hub</span>
            </span>
          </div>
          {account ? (
            <div className="usermenu">
              <span className="username">
                {account.username} <em className="chip chip--lime">{account.role}</em>
              </span>
              <button className="linkbtn" onClick={() => setShowPw((v) => !v)}>Change password</button>
              <button className="linkbtn" onClick={logout}>Log out</button>
            </div>
          ) : (
            <div className="usermenu">
              <button className="linkbtn" onClick={() => { setMode("login"); setShowAuth(true); }}>Log in</button>
              <button className="btn btn--primary btn--sm" onClick={() => { setMode("register"); setShowAuth(true); }}>Create account</button>
            </div>
          )}
        </header>

        <nav className="tabs">
          <TabBtn active={tab === "leaderboard"} label="Leaderboard" onClick={() => setTab("leaderboard")} />
          {account && <TabBtn active={tab === "events"} label="Events" onClick={() => setTab("events")} />}
          {account && <TabBtn active={tab === "mine"} label="My registrations" onClick={() => setTab("mine")} />}
          {isAdmin && <TabBtn active={tab === "admin"} label="Admin" onClick={() => { setTab("admin"); loadSeasons(); }} />}
        </nav>
      </div>

      <div className="stack">
        {account && showPw && token && (
          <PasswordCard token={token} onClose={() => setShowPw(false)} />
        )}

        {notice && <p className="alert alert--ok">{notice}</p>}
        {scanCode && !scanDone && (token || storedToken) && (
          <p className="alert alert--info">Opening scanned registration…</p>
        )}
        {scanCode && !scanDone && !(token || storedToken) && (
          <p className="alert alert--info">Scanned code {scanCode} — sign in as an admin to open it.</p>
        )}
        {scanCode && account && account.role !== "admin" && (
          <p className="alert alert--err">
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
      </div>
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
    <main className="auth-wrap">
      <section className="auth-card rise">
        {s.onBack && <button className="linkbtn" onClick={s.onBack}>← Leaderboard</button>}
        <div className="auth-brand">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/btz-badge.png" alt="Beytenzorg" width={76} height={76} className="auth-logo" />
          <h1 className="h1">Beytenzorg</h1>
        </div>
        <p className="muted" style={{ textAlign: "center" }}>Beyblade X registration &amp; check-in</p>

        {forgot ? (
          <form onSubmit={askReset} className="form">
            <p className="muted" style={{ textAlign: "center" }}>
              Enter your email and an admin will issue you a temporary password.
            </p>
            <input className="input" type="email" placeholder="Email" value={s.email}
              onChange={(e) => s.setEmail(e.target.value)} required />
            {forgotErr && <p className="alert alert--err">{forgotErr}</p>}
            {forgotMsg && <p className="alert alert--ok">{forgotMsg}</p>}
            <button className="btn btn--primary btn--block" type="submit" disabled={busy}>
              {busy ? "Sending…" : "Send reset request"}
            </button>
            <button type="button" className="btn btn--ghost btn--block"
              onClick={() => { setForgot(false); setForgotMsg(""); setForgotErr(""); }}>
              ← Back to sign in
            </button>
          </form>
        ) : (
          <>
            <div className="seg">
              <button className={`seg-btn${s.mode === "register" ? " is-active" : ""}`}
                onClick={() => s.setMode("register")}>Register</button>
              <button className={`seg-btn${s.mode === "login" ? " is-active" : ""}`}
                onClick={() => s.setMode("login")}>Log in</button>
            </div>

            <form onSubmit={s.onSubmit} className="form">
              {s.mode === "register" && (
                <input className="input" placeholder="Username (unique)" value={s.username}
                  onChange={(e) => s.setUsername(e.target.value)} required />
              )}
              <input className="input" type="email" placeholder="Email" value={s.email}
                onChange={(e) => s.setEmail(e.target.value)} required />
              <input className="input" type="password" placeholder="Password (8+ chars)" value={s.password}
                onChange={(e) => s.setPassword(e.target.value)} required />
              {s.error && <p className="alert alert--err">{s.error}</p>}
              {s.notice && <p className="alert alert--ok">{s.notice}</p>}
              <button className="btn btn--primary btn--block" type="submit">
                {s.mode === "register" ? "Create account" : "Sign in"}
              </button>
            </form>
            <button type="button" className="linkbtn" onClick={() => setForgot(true)}>
              Forgot password?
            </button>
          </>
        )}
      </section>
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
    <section className="card">
      <div className="between">
        <h3 className="card-title">Change password</h3>
        <button className="linkbtn" onClick={props.onClose}>Close</button>
      </div>
      <form onSubmit={submit} className="form">
        <input className="input" type="password" placeholder="Current password" value={current}
          onChange={(e) => setCurrent(e.target.value)} required />
        <input className="input" type="password" placeholder="New password (8+ chars)" value={next}
          onChange={(e) => setNext(e.target.value)} required />
        {err && <p className="alert alert--err">{err}</p>}
        {msg && <p className="alert alert--ok">{msg}</p>}
        <button className="btn btn--primary" type="submit" disabled={busy}>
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
      <div className="empty">
        <p style={{ margin: 0 }}>{props.error}</p>
        <button className="btn btn--ghost" style={{ marginTop: 12 }} onClick={props.onRetry}>Try again</button>
      </div>
    );
  }
  if (!props.board) return <p className="muted" style={{ padding: "24px 0" }}>Loading leaderboard…</p>;

  const b = props.board;
  return (
    <>
      <div className="section-head">
        <div>
          <h2 className="h2">{b.season.name}</h2>
          <p className="muted">
            {b.players} ranked player{b.players === 1 ? "" : "s"} · Rank Points, reset each season
          </p>
        </div>
        {!props.signedIn && (
          <button className="btn btn--soft" onClick={props.onSignIn}>Create an account to play</button>
        )}
      </div>

      {b.players === 0 ? (
        <div className="empty">
          <p style={{ margin: 0 }}>Nobody is ranked yet.</p>
          <p className="muted" style={{ margin: "6px 0 0" }}>
            A player appears once they have played 8 rated games — one tournament.
          </p>
        </div>
      ) : (
        b.bands.map((band, bi) => (
          <section key={band.label} className="band rise" style={stagger(bi)}>
            <div className="band-head">
              <span className={band.awarded ? "chip chip--solid" : "chip"}>{band.label}</span>
              <span className="band-count">{band.players.length}</span>
            </div>
            <ol className="board-list">
              {band.players.map((p) => {
                const you = props.username === p.username;
                const cls = `board-row${p.top10 ? " is-top" : ""}${you ? " is-you" : ""}`;
                return (
                  <li key={p.user_id} className={cls}>
                    <span className={`rank${p.top10 ? " is-top" : ""}`}>{p.rank}</span>
                    <span className="board-name">
                      {p.username}
                      {you && <em className="chip chip--solid">you</em>}
                    </span>
                    <span className="board-record">
                      {p.wins}–{p.losses}{p.draws > 0 ? `–${p.draws}` : ""}
                    </span>
                    <span className="board-rp">{p.rating}</span>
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
                  <span className="status" style={dot(STATUS_COLOR[ev.status])}>{STATUS_LABEL[ev.status]}</span>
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
                    <span className="muted">You are registered · {STATUS_LABEL[mineHere.status]}</span>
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
    <section className="panel rise" style={{ marginTop: 18 }}>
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
  const p1Win = done && m.winner === "player1";
  const p2Win = done && m.winner === "player2";
  return (
    <div className="match-row">
      <PlayerSideCell p={m.player1} win={p1Win} dim={done && p2Win} username={username} align="left" />
      <span className="match-score">
        {done ? (m.scores || "win") : <em className="match-state">{m.state || "pending"}</em>}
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

/* ---------- my registrations (R4: upload bey photo + parts) ---------- */

function MyPanel(props: {
  registrations: RegistrationView[];
  token: string;
  onChanged: () => Promise<void>;
}) {
  if (props.registrations.length === 0) {
    return (
      <section>
        <h2 className="h2" style={{ marginBottom: 12 }}>My registrations</h2>
        <p className="empty">You haven&apos;t registered for any event yet.</p>
      </section>
    );
  }
  return (
    <section>
      <h2 className="h2" style={{ marginBottom: 12 }}>My registrations</h2>
      <div className="card-grid">
        {props.registrations.map((r, idx) => (
          <ParticipantBeyCard
            key={r.id}
            reg={r}
            token={props.token}
            onChanged={props.onChanged}
            style={stagger(idx)}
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
      <h2 className="h2" style={{ marginBottom: 12 }}>Admin</h2>
      <div className="card-grid">
        <SeasonForm token={props.token} seasons={props.seasons} onChanged={props.onSeasonsChanged} />
        <EventForm token={props.token} seasons={props.seasons} onCreated={props.onSeasonsChanged} />
        <UsersCard token={props.token} />
      </div>

      <div className="section-head">
        <h2 className="h2">All events</h2>
        <button className="btn btn--ghost btn--sm" onClick={props.onAdminEvents}>Load all events</button>
      </div>
      <div className="card-grid">
        {props.events.map((ev, idx) => (
          <article key={ev.id} className="card card--hover rise" style={stagger(idx)}>
            <div className="between">
              <h3 className="card-title">{ev.name}</h3>
              <span className="status" style={dot(STATUS_COLOR[ev.status])}>{STATUS_LABEL[ev.status]}</span>
            </div>
            <p className="muted">{fmtDateTime(ev.date)} · {fmtPrice(ev.price_idr)} · {gFormat(ev.deck_size)}</p>
            <p className="muted">Season: {ev.season_name || ev.season_id}</p>
            {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
              <a className="link"
                href={(syncMsg?.id === ev.id && syncMsg.bracketUrl) || ev.challonge_url || undefined}
                target="_blank" rel="noreferrer">
                Challonge bracket ↗
              </a>
            )}
            <div className="row" style={{ alignItems: "center" }}>
              {["draft", "open", "closed", "completed"].map((st) => (
                <button key={st} className="btn btn--ghost btn--sm"
                  disabled={ev.status === st}
                  onClick={() => props.onStatus(ev.id, st)}>
                  {STATUS_LABEL[st]}
                </button>
              ))}
              <button className="btn btn--ghost btn--sm"
                onClick={() => props.onReview(ev.id)}>
                Review registrations
              </button>
              {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
                <button className="btn btn--ghost btn--sm"
                  onClick={() => setViewingMatchesId(viewingMatchesId === ev.id ? null : ev.id)}>
                  {viewingMatchesId === ev.id ? "Hide matches" : "View matches"}
                </button>
              )}
              <button className="btn btn--soft btn--sm"
                title="Creates the event's two-stage Challonge bracket (groups → double elim) if it doesn't exist yet, then adds every confirmed participant."
                disabled={syncing === ev.id}
                onClick={() => syncBracket(ev.id)}>
                {syncing === ev.id ? "Syncing…" : "Create bracket + add confirmed"}
              </button>
              {(ev.challonge_url || (syncMsg?.id === ev.id && syncMsg.bracketUrl)) && (
                <button className="btn btn--soft btn--sm"
                  title="Reads the bracket's finished matches and applies any new ones to the season's Rank Points. Safe to press again."
                  disabled={syncing === ev.id}
                  onClick={() => syncRatings(ev.id)}>
                  {syncing === ev.id ? "Syncing…" : "Sync results → RP"}
                </button>
              )}
            </div>
            {syncMsg?.id === ev.id && (
              <p className={syncMsg.ok ? "alert alert--ok" : "alert alert--err"}>{syncMsg.text}</p>
            )}
            {ratingMsg?.id === ev.id && (
              <p className={ratingMsg.ok ? "alert alert--ok" : "alert alert--err"}>{ratingMsg.text}</p>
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
    <section className="card">
      <h3 className="card-title">Admins</h3>
      <p className="muted">
        Promote a participant here. They sign in again and see the admin tab.
        If someone is locked out, issue them a temporary password.
      </p>
      {users === null ? (
        err ? <p className="alert alert--err">{err}</p> : <div className="skeleton" style={{ height: 52 }} />
      ) : (
        <div className="stack" style={{ gap: 6 }}>
          {users.map((u) => (
            <div key={u.id} className="user-row">
              <span className="user-who">
                <span className="board-name">
                  {u.username}
                  <em className="chip chip--lime">{u.role}</em>
                  {u.password_reset_requested && <em className="chip chip--warn">wants reset</em>}
                </span>
                <span className="board-record">{u.email}</span>
              </span>
              <span className="row" style={{ alignItems: "center", flexWrap: "nowrap" }}>
                <button className="btn btn--ghost btn--sm" disabled={busy === u.id} onClick={() => reset(u)}>
                  {busy === u.id ? "Working…" : "Reset password"}
                </button>
                <button className="btn btn--ghost btn--sm" disabled={busy === u.id} onClick={() => toggle(u)}>
                  {busy === u.id ? "Working…" : u.role === "admin" ? "Make participant" : "Make admin"}
                </button>
              </span>
            </div>
          ))}
        </div>
      )}
      {temp && (
        <p className="temp-pw">
          Temporary password for <strong>{temp.username}</strong>:{" "}
          <code>{temp.password}</code>
          <br />
          <span className="muted">Shown once — pass it on; they change it after signing in.</span>
        </p>
      )}
      {msg && <p className="alert alert--ok">{msg}</p>}
      {users !== null && err && <p className="alert alert--err">{err}</p>}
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
    <form className="card" onSubmit={submit}>
      <h3 className="card-title">New season</h3>
      <p className="muted">Existing: {props.seasons.map((s) => s.name).join(", ") || "none"}</p>
      <input className="input" placeholder="Name e.g. 2026-1" value={name} onChange={(e) => setName(e.target.value)} required />
      <label className="field">Start <input className="input" type="date" value={start} onChange={(e) => setStart(e.target.value)} required /></label>
      <label className="field">End <input className="input" type="date" value={end} onChange={(e) => setEnd(e.target.value)} required /></label>
      {err && <p className="alert alert--err">{err}</p>}
      <button className="btn btn--primary" type="submit">Create season</button>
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
    <form className="card" onSubmit={submit}>
      <h3 className="card-title">New event</h3>
      <select className="input" value={seasonId} onChange={(e) => setSeasonId(e.target.value)} required>
        <option value="">Season…</option>
        {props.seasons.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
      </select>
      <input className="input" placeholder="Event name" value={name} onChange={(e) => setName(e.target.value)} required />
      <label className="field">Date &amp; time
        <input className="input" type="datetime-local" value={date} onChange={(e) => setDate(e.target.value)} required />
      </label>
      <input className="input" placeholder="Location (optional)" value={location} onChange={(e) => setLocation(e.target.value)} />
      <div className="row">
        <label className="field">Price (IDR)
          <input className="input" type="number" min={0} value={price} onChange={(e) => setPrice(e.target.value)} />
        </label>
        <label className="field">Format
          <select className="input" value={deck} onChange={(e) => setDeck(e.target.value)}>
            <option value="1">1G — 1 bey (3 parts)</option>
            <option value="3">3G — 3 beys (9 parts)</option>
            <option value="4">4G — 4 beys (12 parts)</option>
            <option value="5">5G — 5 beys (15 parts)</option>
          </select>
        </label>
        <label className="field">Status
          <select className="input" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="draft">draft</option>
            <option value="open">open</option>
            <option value="closed">closed</option>
          </select>
        </label>
      </div>
      <p className="muted">Format = how many beys each player must register (each bey = Blade + Ratchet + Bit). Events made here are always rated.</p>
      <input className="input" placeholder="Challonge link (optional)" value={link} onChange={(e) => setLink(e.target.value)} />
      {err && <p className="alert alert--err">{err}</p>}
      <button className="btn btn--primary" type="submit">Create event</button>
    </form>
  );
}

/* ---------- primitives ---------- */

function TabBtn(props: { active: boolean; label: string; onClick: () => void }) {
  return (
    <button className={`tab${props.active ? " is-active" : ""}`} onClick={props.onClick}>{props.label}</button>
  );
}

// Staggered entrance: `--i` feeds the `.rise` animation delay.
function stagger(i: number): React.CSSProperties {
  return { "--i": i } as React.CSSProperties;
}

// Status-pill colour arrives as the `--dot` custom property.
function dot(color: string): React.CSSProperties {
  return { "--dot": color } as React.CSSProperties;
}
