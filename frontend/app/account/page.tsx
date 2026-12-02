"use client";

// /account — who you are signed in as, your password, and the way out (R1.7).
//
// It exists because the signed-in app's own top bar is gone: the navbar is the
// one piece of chrome now (D63), so the account actions it used to hold need a
// URL of their own. Logging out lives in the navbar; the password form is here.

import { FormEvent, useState } from "react";
import Link from "next/link";
import { Navbar } from "@/components/navbar";
import { FamilySettingsCard } from "@/components/family";
import { changePassword } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { failureMessage } from "@/lib/failure";
import { useRequireAuth } from "@/lib/session";

export default function AccountPage() {
  const { token, account } = useRequireAuth();
  const { t } = useT();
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
      setErr(failureMessage(ex, t, t("Could not change the password")));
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
                <h3 className="card-title">{t("Signed in as")}</h3>
                <p className="muted">
                  {account.username} · {account.email} ·{" "}
                  <em className="chip chip--lime">
                    {t(account.role === "admin" ? "Admin" : account.role === "staff" ? "Desk" : "Participant")}
                  </em>
                </p>
                <div className="row">
                  <Link className="link" href="/me">
                    {t("My profile →")}
                  </Link>
                  <Link className="link" href="/me/registrations">
                    {t("My registrations →")}
                  </Link>
                </div>
              </section>

              {token && <FamilySettingsCard token={token} />}

              <section className="card">
                <h3 className="card-title">{t("Change password")}</h3>
                <p className="muted">
                  {t("This is how you replace a temporary password an admin handed you.")}
                </p>
                <form onSubmit={submit} className="form">
                  <input className="input" type="password" placeholder={t("Current password")} value={current}
                    onChange={(e) => setCurrent(e.target.value)} required />
                  <input className="input" type="password" placeholder={t("New password (8+ chars)")} value={next}
                    onChange={(e) => setNext(e.target.value)} required />
                  {err && <p className="alert alert--err">{err}</p>}
                  {msg && <p className="alert alert--ok">{msg}</p>}
                  <button className="btn btn--primary" type="submit" disabled={busy}>
                    {t(busy ? "Saving…" : "Update password")}
                  </button>
                </form>
              </section>
            </>
          ) : (
            <p className="faint">{t("Signing you in…")}</p>
          )}
        </div>
      </main>
    </>
  );
}
