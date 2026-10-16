"use client";

// /account — who you are signed in as, your password, and the way out (R1.7).
//
// It exists because the signed-in app's own top bar is gone: the navbar is the
// one piece of chrome now (D63), so the account actions it used to hold need a
// URL of their own. Logging out lives in the navbar; the password form is here.

import { FormEvent, useState } from "react";
import Link from "next/link";
import { Navbar } from "@/components/navbar";
import { changePassword } from "@/lib/api";
import { useRequireAuth } from "@/lib/session";

export default function AccountPage() {
  const { token, account } = useRequireAuth();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!token) return;
    setErr("");
    setMsg("");
    setBusy(true);
    try {
      const res = await changePassword(token, current, next);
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
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          {account ? (
            <>
              <section className="card">
                <h3 className="card-title">Signed in as</h3>
                <p className="muted">
                  {account.username} · {account.email} ·{" "}
                  <em className="chip chip--lime">{account.role}</em>
                </p>
                <div className="row">
                  <Link className="link" href="/me">
                    My profile →
                  </Link>
                  <Link className="link" href="/me/registrations">
                    My registrations →
                  </Link>
                </div>
              </section>

              <section className="card">
                <h3 className="card-title">Change password</h3>
                <p className="muted">
                  This is how you replace a temporary password an admin handed you.
                </p>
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
            </>
          ) : (
            <p className="faint">Signing you in…</p>
          )}
        </div>
      </main>
    </>
  );
}
