"use client";

// /join/<code> — the event join page (R2.4, PAGES §3).
//
// This is the link that gets shared into a WhatsApp group on tournament
// morning, and the QR printed on the flyer encodes exactly this URL. It is the
// one public door into a single event (D63) — the board is the only other page
// a stranger may read — so it resolves the code with no token at all, and it
// never loses the code on the way through sign-in: `?next=` carries this URL
// back, so somebody who taps the link, signs in and returns lands on the join
// button rather than on a general events list.
//
// The page answers one question at a time: *which event is this?* and then *am
// I in it?* — and once you are in, it hands you the desk QR card, because that
// card is the point of the whole QR system (D58).

import { useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { Navbar } from "@/components/navbar";
import {
  ApiAuthError,
  EventView,
  gFormat,
  myRegistrations,
  registerForEvent,
  RegistrationView,
  resolveJoinCode,
} from "@/lib/api";
import { signOut, useSession } from "@/lib/session";
import { dot, fmtDateTime, fmtPrice, statusColor, statusLabel } from "@/lib/ui";

export default function JoinPage() {
  const params = useParams<{ code: string }>();
  const code = (params?.code ?? "").toString();
  const self = `/join/${code}`;

  const session = useSession();

  const [ev, setEv] = useState<EventView | null>(null);
  const [missing, setMissing] = useState(false);
  const [mine, setMine] = useState<RegistrationView | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  // The lookup needs no token — that is the point of the page.
  useEffect(() => {
    if (!code) return;
    let alive = true;
    resolveJoinCode(code).then(
      (res) => {
        if (alive) setEv(res.event);
      },
      () => {
        if (alive) setMissing(true);
      },
    );
    return () => {
      alive = false;
    };
  }, [code]);

  // Once there is a session, the page answers the visitor's real question: am I
  // already in this event? A cancelled registration is not "in" — that player
  // can register again (R3.1).
  useEffect(() => {
    if (!ev || !session.ready || !session.token) return;
    let alive = true;
    myRegistrations(session.token).then(
      (res) => {
        if (!alive) return;
        setMine(
          res.registrations.find((r) => r.event.id === ev.id && r.status !== "cancelled") ?? null,
        );
      },
      (err) => {
        if (!alive) return;
        if (err instanceof ApiAuthError) signOut();
      },
    );
    return () => {
      alive = false;
    };
  }, [ev, session.ready, session.token]);

  async function join() {
    if (!ev || !session.token) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const res = await registerForEvent(session.token, ev.id);
      setMine(res.registration);
      setNotice(res.message);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not join this event.");
    } finally {
      setBusy(false);
    }
  }

  // Unknown code: a plain sentence with the code in it, so somebody who
  // mistyped it can see what they typed (never an error code).
  if (missing) {
    return (
      <>
        <Navbar />
        <main className="auth-wrap">
          <section className="auth-card rise">
            <h1 className="h2">That link doesn&apos;t open an event</h1>
            <p className="muted">
              We couldn&apos;t find an event with the code <strong className="tnum">{code}</strong>.
              Ask for the link again, or check the code for a typo.
            </p>
            <Link className="btn btn--primary btn--block" href="/">
              Back to the leaderboard
            </Link>
          </section>
        </main>
      </>
    );
  }

  if (!ev) {
    return (
      <>
        <Navbar />
        <main className="app">
          <p className="alert alert--info">Opening the event…</p>
        </main>
      </>
    );
  }

  const open = ev.status === "open";
  const signedIn = session.ready && !!session.token;
  const next = encodeURIComponent(self);

  return (
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          <article className="panel panel--cream rise">
            <div className="between">
              <h1 className="h2" style={{ margin: 0 }}>{ev.name}</h1>
              <span className="status" style={dot(statusColor(ev.status))}>{statusLabel(ev.status)}</span>
            </div>
            <p className="muted" style={{ marginTop: 8 }}>
              {fmtDateTime(ev.date)} · {ev.location || "TBA"} · <strong>{gFormat(ev.deck_size)}</strong>
              {ev.is_rated ? " · rated" : " · friendly"}
            </p>
            <p className="price">{ev.price_idr > 0 ? fmtPrice(ev.price_idr) : "Free"}</p>
            {ev.notes && <p className="muted">{ev.notes}</p>}

            {notice && <p className="alert alert--ok" style={{ marginTop: 10 }}>{notice}</p>}
            {error && <p className="alert alert--err" style={{ marginTop: 10 }}>{error}</p>}

            {mine ? (
              <div style={{ marginTop: 14 }}>
                <p className="alert alert--ok" style={{ margin: 0 }}>
                  You&apos;re in ✓ — {statusLabel(mine.status)}.
                </p>
                {/* The desk QR card is what this whole flow is for (D58), so it
                    is the first thing offered once they are registered. */}
                <Link className="btn btn--primary btn--block" href="/me/registrations" style={{ marginTop: 8 }}>
                  Show my desk QR
                </Link>
                <p className="muted">
                  Declaring a deck is optional — you can show this QR at the desk
                  with nothing declared at all.
                </p>
              </div>
            ) : !signedIn ? (
              <div style={{ marginTop: 14 }}>
                <p className="muted">
                  {open
                    ? "Sign in or create an account, and you'll land right back here to join."
                    : "The code is kept, so you can still open this event afterwards."}
                </p>
                <Link className="btn btn--primary btn--block" href={`/login?next=${next}`}>
                  Sign in to join
                </Link>
                <p className="muted" style={{ marginTop: 8 }}>
                  New here?{" "}
                  <Link className="link" href={`/register?next=${next}`}>Create an account</Link>
                </p>
              </div>
            ) : open ? (
              <button className="btn btn--primary btn--block" style={{ marginTop: 14 }}
                disabled={busy} onClick={join}>
                {busy ? "Joining…" : "Join this event"}
              </button>
            ) : (
              <p className="muted" style={{ marginTop: 14 }}>
                {ev.status === "draft"
                  ? "This event isn't open yet — the link works once the admin opens registration."
                  : "Registration for this event is closed."}
              </p>
            )}
          </article>
        </div>
      </main>
    </>
  );
}
