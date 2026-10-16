"use client";

// Sign in. The board is public (D63), so this page is only ever reached on the
// way to something that needs an account — `?next=` is where they were headed,
// and the form sends them on there instead of dumping everyone on one page.

import { FormEvent, useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { AuthLayout, Field } from "@/components/auth";
import { ApiAuthError, login } from "@/lib/api";
import { safeNext, setSession, useQueryParam, useSession } from "@/lib/session";

export default function LoginPage() {
  const router = useRouter();
  const session = useSession();
  const next = safeNext(useQueryParam("next"));

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [show, setShow] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  // Someone who is already signed in has no business on this page.
  useEffect(() => {
    if (session.ready && session.token) router.replace(next);
  }, [session.ready, session.token, router, next]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const res = await login(email, password);
      setSession(res.token, res.user);
      router.replace(next);
    } catch (err) {
      setError(authMessage(err));
      setBusy(false);
    }
  }

  return (
    <AuthLayout
      title="Welcome back"
      sub="Sign in to manage your deck, your registrations and your matches."
      asideTitle={
        <>
          Own the
          <br />
          season.
        </>
      }
      asideSub="Register, get your deck checked in, and climb the Rank Points table — every rated match counts."
      foot={
        <>
          New here? <Link className="link" href={`/register?next=${encodeURIComponent(next)}`}>Create an account</Link>
        </>
      }
    >
      <form className="stack" onSubmit={submit}>
        <Field label="Email">
          <input
            className="input"
            type="email"
            autoComplete="email"
            inputMode="email"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </Field>

        <Field label="Password">
          <span className="input-wrap">
            <input
              className="input"
              type={show ? "text" : "password"}
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <button
              className="linkbtn"
              type="button"
              onClick={() => setShow((v) => !v)}
              style={{ position: "absolute", right: 10, fontSize: 12 }}
            >
              {show ? "Hide" : "Show"}
            </button>
          </span>
        </Field>

        <div className="between">
          <span />
          <Link className="link" href="/forgot">
            Forgot password?
          </Link>
        </div>

        {error && <p className="alert alert--err">{error}</p>}

        <button className="btn btn--primary btn--block" type="submit" disabled={busy}>
          {busy ? "Signing in…" : "Sign in"}
        </button>
      </form>

      <div className="row" style={{ gap: 12, color: "var(--faint)", fontSize: 12 }}>
        <span style={{ height: 1, flex: 1, background: "var(--border-strong)" }} /> or{" "}
        <span style={{ height: 1, flex: 1, background: "var(--border-strong)" }} />
      </div>

      <Link className="btn btn--ghost btn--block" href={`/register?next=${encodeURIComponent(next)}`}>
        Create an account
      </Link>
    </AuthLayout>
  );
}

// The API's own words when it has a useful one ("invalid email or password"),
// and something plainer when the failure was the network.
function authMessage(err: unknown): string {
  if (err instanceof ApiAuthError) return "Your session expired — sign in again.";
  const msg = err instanceof Error ? err.message : "";
  if (!msg || msg.startsWith("HTTP") || msg === "Failed to fetch") {
    return "Could not reach the server. Check your connection and try again.";
  }
  return msg;
}
