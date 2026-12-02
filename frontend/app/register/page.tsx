"use client";

// Create an account. One screen, three fields, and a username that is checked as
// you type rather than rejected on submit — people do this at the venue, in a
// queue, on a phone.

import { FormEvent, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { AuthLayout, Field } from "@/components/auth";
import { ApiError, register } from "@/lib/api";
import { authFailureMessage } from "@/lib/auth-error";
import { useT } from "@/lib/i18n";
import { safeNext, setSession, useQueryParam, useSession } from "@/lib/session";
import { normalizeUsername, usernameProblem } from "@/lib/username";

const STEPS: [string, string][] = [
  ["Create your account", "Pick a unique username — it is how you appear on the board."],
  ["Check in your deck", "Optional: declare your beys and add one deck photo. Skipping it costs you nothing."],
  ["Play rated events", "The bracket is synced when it finishes, and your Rank Points follow."],
];

export default function RegisterPage() {
  const router = useRouter();
  const session = useSession();
  const { t } = useT();
  const next = safeNext(useQueryParam("next"));

  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [show, setShow] = useState(false);
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [usernameTouched, setUsernameTouched] = useState(false);
  // A taken name can only be known by asking the server, so it arrives on
  // submit (409) and is shown under the username field, not the generic alert.
  const [usernameServerError, setUsernameServerError] = useState("");

  // D85 — say what is wrong under the field, and only when there is something
  // to say. A 1–2 character name is a state you pass through while typing, so
  // length waits for blur; a disallowed character can be named immediately.
  const usernameIssue = usernameProblem(username);
  const showUsernameIssue =
    usernameIssue !== null &&
    (usernameTouched || usernameIssue === "characters" || normalizeUsername(username).length > 20);
  const usernameMessage =
    usernameIssue === "length"
      ? t("Username must be 3–20 characters.")
      : usernameIssue === "characters"
        ? t("Use only letters, numbers, spaces, dots, dashes, apostrophes or underscores.")
        : t("Username must start and end with a letter, number or underscore.");

  useEffect(() => {
    if (session.ready && session.token) router.replace(next);
  }, [session.ready, session.token, router, next]);

  const strength = useMemo(() => passwordStrength(password), [password]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    if (password !== confirm) {
      setError(t("The two passwords do not match."));
      return;
    }
    setBusy(true);
    try {
      const res = await register(email, password, username);
      setSession(res.token, res.user);
      router.replace(next);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && /username/i.test(err.message)) {
        setUsernameServerError(t("That username is already taken. Try another."));
        setUsernameTouched(true);
        setError("");
      } else {
        // R1.10 — the same refusal vocabulary as sign-in: a disabled account
        // names its fix, a throttled one quotes the wait, and the API's
        // field-named 422s are kept as they are.
        setError(authFailureMessage(err, t));
      }
      setBusy(false);
    }
  }

  return (
    <AuthLayout
      title={t("Create your account")}
      sub={t("Your username is what the world sees — on the board, and in the bracket.")}
      asideTitle={
        <>
          {t("Three steps")}
          <br />
          {t("to the stage.")}
        </>
      }
      steps={STEPS.map(([head, body]) => [t(head), t(body)] as [string, string])}
      foot={
        <>
          {t("Already registered?")}{" "}
          <Link className="link" href={`/login?next=${encodeURIComponent(next)}`}>
            {t("Sign in instead")}
          </Link>
        </>
      }
    >
      <form className="stack" onSubmit={submit}>
        <Field
          label={t("Username")}
          hint={
            usernameServerError || showUsernameIssue ? (
              <span id="username-hint" role="alert" style={{ color: "var(--danger)", fontSize: 11.5, fontWeight: 600 }}>
                {usernameServerError || usernameMessage}
              </span>
            ) : (
              <span id="username-hint" className="faint" style={{ fontSize: 11.5, fontWeight: 600 }}>
                {t("3–20 · letters, numbers, spaces, . _ ' - · shows on the leaderboard")}
              </span>
            )
          }
        >
          <input
            className="input"
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            minLength={3}
            maxLength={20}
            pattern="[A-Za-z0-9_](?:[A-Za-z0-9 ._'-]{1,18}[A-Za-z0-9_])?"
            title={t("Start and end with a letter, number or underscore")}
            aria-invalid={showUsernameIssue || usernameServerError !== ""}
            aria-describedby="username-hint"
            required
            value={username}
            onChange={(e) => {
              setUsername(e.target.value);
              setUsernameServerError("");
            }}
            onBlur={() => {
              setUsernameTouched(true);
              // Match what the API stores: collapse the whitespace so a name
              // is judged on its normalised form, not on a trailing space.
              setUsername((v) => normalizeUsername(v));
            }}
          />
        </Field>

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

        <Field
          label={t("Password")}
          hint={
            <>
              <span className="meter" aria-hidden="true">
                {[0, 1, 2, 3].map((i) => (
                  <i key={i} className={i < strength.score ? "on" : ""} />
                ))}
              </span>
              <span className="meter-lbl" style={{ color: strength.color }}>
                {t(strength.label)}
              </span>
            </>
          }
        >
          <span className="input-wrap">
            <input
              className="input"
              type={show ? "text" : "password"}
              autoComplete="new-password"
              minLength={8}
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
              {t(show ? "Hide" : "Show")}
            </button>
          </span>
        </Field>

        <Field label={t("Confirm password")}>
          <input
            className="input"
            type={show ? "text" : "password"}
            autoComplete="new-password"
            required
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </Field>

        <label className="row" style={{ gap: 9, color: "var(--muted)", fontSize: 12.5, fontWeight: 600, alignItems: "flex-start", cursor: "pointer" }}>
          <input
            type="checkbox"
            className="cbx"
            checked={agreed}
            onChange={(e) => setAgreed(e.target.checked)}
            required
          />
          <span>{t("I agree to the club rules, and to my match results and username appearing on the public leaderboard.")}</span>
        </label>

        {error && <p className="alert alert--err">{error}</p>}

        <button className="btn btn--primary btn--block" type="submit" disabled={busy}>
          {t(busy ? "Creating…" : "Create account")}
        </button>
      </form>
    </AuthLayout>
  );
}

// Deliberately forgiving: it is a hint, not a gate. The API owns the real rule.
function passwordStrength(value: string): { score: number; label: string; color?: string } {
  if (!value) {
    return { score: 0, label: "Use 8+ characters with a number and a symbol." };
  }
  let score = 0;
  if (value.length >= 8) score++;
  if (/[a-z]/.test(value) && /[A-Z]/.test(value)) score++;
  if (/\d/.test(value)) score++;
  if (/[^A-Za-z0-9]/.test(value)) score++;
  const labels = ["Too short", "Weak", "Fair", "Good", "Strong"];
  return {
    score,
    label: labels[score],
    color: score >= 3 ? "var(--brand-bright)" : score === 2 ? "var(--warn)" : "var(--faint)",
  };
}
