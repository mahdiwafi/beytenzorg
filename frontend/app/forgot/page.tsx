"use client";

// Forgot password. There is no reset email — no mail service (D44) — so a
// signed-out player asks, and an admin hands them a one-time temporary password
// (R1.7). The answer is identical whether or not the email is registered, which
// is why this screen has exactly one confirmation state.

import { FormEvent, useState } from "react";
import Link from "next/link";
import { AuthLayout, Field } from "@/components/auth";
import { requestPasswordReset } from "@/lib/api";
import { useT } from "@/lib/i18n";

export default function ForgotPage() {
  const { t } = useT();
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      await requestPasswordReset(email);
    } catch {
      // Deliberately ignored: the screen must not reveal whether the address
      // exists, and the request is retryable anyway.
    }
    setBusy(false);
    setSent(true);
  }

  return (
    <AuthLayout
      solo
      title={t("Forgot your password?")}
      sub={t("Enter the email on your account and an admin will check the request. There is no reset email — the admin knows your username and hands you a one-time temporary password. Sign in with it, then set your own under Account.")}
      asideTitle=""
    >
      {sent ? (
        <>
          <p className="alert alert--ok">
            {t("Request received. An admin will hand you a temporary password at the next event. Sign in with it, then set your own under Account.")}
          </p>
          <Link className="btn btn--ghost btn--block" href="/login">
            {t("← Back to sign in")}
          </Link>
        </>
      ) : (
        <>
          <form className="stack" onSubmit={submit}>
            <Field label={t("Email")}>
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
            <button className="btn btn--primary btn--block" type="submit" disabled={busy}>
              {t(busy ? "Sending…" : "Send reset request")}
            </button>
          </form>
          <Link className="btn btn--ghost btn--block" href="/login">
            {t("← Back to sign in")}
          </Link>
        </>
      )}
    </AuthLayout>
  );
}
