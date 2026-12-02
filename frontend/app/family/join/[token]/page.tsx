"use client";

// /family/join/<token> — the public family invite page (R15.2/R15.3, PAGES 4b).
//
// The manager shares this link outside the app. The page must say what is being
// joined and who is joining before the one button that changes any membership.
// The token is only a path segment: it is never put in a title, a query or an
// analytics call, and the server stores only its hash.

import { useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { Navbar } from "@/components/navbar";
import { familyDisplayName } from "@/components/family";
import {
  acceptFamilyInvite,
  ApiAuthError,
  ApiError,
  FamilyInvitePreview,
  FamilyView,
  previewFamilyInvite,
} from "@/lib/api";
import { failureMessage } from "@/lib/failure";
import { localeTag, useT, type Translate } from "@/lib/i18n";
import { signOut, useSession } from "@/lib/session";
import { fmtDateTime } from "@/lib/ui";

type InviteState = "loading" | "ready" | "invalid";

export default function FamilyJoinPage() {
  const params = useParams<{ token: string }>();
  const token = (params?.token ?? "").toString();
  const self = `/family/join/${token}`;
  const session = useSession();
  const { locale, t } = useT();

  const [state, setState] = useState<InviteState>("loading");
  const [preview, setPreview] = useState<FamilyInvitePreview | null>(null);
  const [invalid, setInvalid] = useState<{ code?: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [accepted, setAccepted] = useState<FamilyView | null>(null);

  useEffect(() => {
    if (!token) return;
    let alive = true;
    previewFamilyInvite(token).then(
      (p) => {
        if (!alive) return;
        setPreview(p);
        setState("ready");
      },
      (ex) => {
        if (!alive) return;
        // R1.11 — the API's code decides the sentence, not its English prose.
        setInvalid({ code: ex instanceof ApiError ? ex.code : undefined });
        setState("invalid");
      },
    );
    return () => {
      alive = false;
    };
  }, [token]);

  async function accept() {
    if (!session.token) return;
    setBusy(true);
    setError("");
    try {
      const res = await acceptFamilyInvite(session.token, token);
      setAccepted(res.family);
    } catch (ex) {
      if (ex instanceof ApiAuthError) signOut();
      else setError(failureMessage(ex, t, t("Could not join this family.")));
    } finally {
      setBusy(false);
    }
  }

  function switchAccount() {
    signOut();
    setAccepted(null);
    setError("");
  }

  if (state === "invalid") {
    return (
      <>
        <Navbar />
        <main className="auth-wrap">
          <section className="auth-card rise">
            <h1 className="h2">{t("This family invite doesn't work")}</h1>
            <p className="muted">{inviteErrorCopy(invalid?.code, t)}</p>
            <p className="muted">
              {t("An invite link works once and expires after 24 hours. Ask the family manager for a new link.")}
            </p>
            <Link className="btn btn--primary btn--block" href="/account">
              {t("Go to account settings")}
            </Link>
          </section>
        </main>
      </>
    );
  }

  if (state === "loading" || !preview) {
    return (
      <>
        <Navbar />
        <main className="app">
          <p className="alert alert--info">{t("Opening the family invite…")}</p>
        </main>
      </>
    );
  }

  const name = familyDisplayName(preview.leader_username, locale);
  const signedIn = session.ready && !!session.token && !!session.account;
  const signedOut = session.ready && !session.token;
  const next = encodeURIComponent(self);

  if (accepted) {
    const acceptedName = familyDisplayName(accepted.leader_username, locale);
    return (
      <>
        <Navbar />
        <main className="auth-wrap">
          <section className="auth-card rise">
            <h1 className="h2">{t("You're in {family}.", { family: acceptedName })}</h1>
            <p className="muted">
              {accepted.status === "active" || accepted.status === "update_pending"
                ? t("{leader} still needs to submit the family update for admin review. You can be added to events after that review is approved.", { leader: `@${accepted.leader_username}` })
                : t("{leader} still needs to submit the family for admin review. You can be added to events after that review is approved.", { leader: `@${accepted.leader_username}` })}
            </p>
            <Link className="btn btn--primary btn--block" href="/account">
              {t("Go to account settings")}
            </Link>
          </section>
        </main>
      </>
    );
  }

  return (
    <>
      <Navbar />
      <main className="auth-wrap">
        <section className="auth-card rise" style={{ maxWidth: 620 }}>
          <p className="kicker">{t("Family invitation")}</p>
          <h1 className="h2">{name}</h1>
          <p className="muted">
            {t("Led by @{leader}. This link works once and expires {time}.", {
              leader: preview.leader_username,
              time: fmtDateTime(preview.expires_at, localeTag(locale)),
            })}
          </p>

          {signedOut && (
            <>
              <p className="muted">
                {t("Sign in, or create an account, and you'll come right back to this invitation.")}
              </p>
              <Link className="btn btn--primary btn--block" href={`/login?next=${next}`}>
                {t("Sign in to accept")}
              </Link>
              <p className="muted" style={{ marginTop: 10 }}>
                {t("New here?")}{" "}
                <Link className="link" href={`/register?next=${next}`}>{t("Create an account")}</Link>
              </p>
            </>
          )}

          {!session.ready && <p className="muted">{t("Checking your account…")}</p>}

          {signedIn && session.account && (
            <>
              <div className="family-warning">
                <p>
                  <strong>
                    {t("You are signed in as @{account}. Accepting will add @{account} to {family}.", {
                      account: session.account.username,
                      family: name,
                    })}
                  </strong>
                </p>
                <p className="muted">
                  {t("The family manager can only register you for events, cancel a registration the desk has not verified, and mark you arriving late or at the desk. They cannot sign in as you, change your password or profile, or alter your match results. Rank Points and rank are calculated from your matches; no family setting edits them.")}
                </p>
              </div>
              {error && <p className="alert alert--err">{error}</p>}
              <button className="btn btn--primary btn--block" disabled={busy} onClick={accept}>
                {t(busy ? "Accepting…" : "Accept invitation")}
              </button>
              <button className="linkbtn" style={{ marginTop: 10 }} onClick={switchAccount}>
                {t("Sign out and use another account")}
              </button>
            </>
          )}
        </section>
      </main>
    </>
  );
}

// R1.11 — one sentence per code the invite lookup can answer with, so the page
// never shows the API's English and never has to read its prose with a regex.
function inviteErrorCopy(code: string | undefined, t: Translate): string {
  switch (code) {
    case "not_found":
      return t("We couldn't find this family invite. Check that the whole link was copied.");
    case "invite_expired":
      return t("This invite has expired. Ask the family manager for a new link.");
    case "invite_used":
      return t("This invite has already been used. Ask the family manager for a new link.");
    case "invite_revoked":
      return t("This invite was replaced by a newer link. Use the newest one from the family manager.");
    case "invite_unavailable":
      return t("This invite is no longer usable. Ask the family manager for a new link.");
    case "family_pending":
    case "family_not_active":
      return t("This family is not accepting members right now — it may already be waiting for admin review.");
    default:
      return t("This invite is not available.");
  }
}
