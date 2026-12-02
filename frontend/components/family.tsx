"use client";

// R15/D108 — the family manager's screens.
//
// A family is an authorization relationship, not a shared identity: every
// member keeps their own account, RP and history. These panels are therefore
// only about *acting for* another active account: inviting, submitting the
// whole family for review, registering members, showing one desk QR, and the
// late/at-desk/cancel actions the server already allows for a normal player.

import { useEffect, useMemo, useState } from "react";
import { QRCodeSVG } from "qrcode.react";
import {
  ApiAuthError,
  ApiError,
  approveFamily,
  adminFamilies,
  cancelRegistration,
  createFamily,
  disbandFamily,
  FamilyMember,
  FamilyView,
  family,
  familyRegistrations,
  generateFamilyInvite,
  leaveFamily,
  markArrivingLate,
  markAtDesk,
  removeFamilyMember,
  registerForEvent,
  RegistrationView,
  rejectFamily,
  submitFamily,
  submitFamilyUpdate,
} from "@/lib/api";
import { failureMessage } from "@/lib/failure";
import { localeTag, useT, type Locale, type Translate } from "@/lib/i18n";
import { signOut } from "@/lib/session";
import { fmtDateTime, statusLabel } from "@/lib/ui";

export function familyDisplayName(leader: string, locale: Locale): string {
  return locale === "id" ? `Keluarga ${leader}` : `${leader}'s Family`;
}

function familyStatusLabel(status: FamilyView["status"], t: Translate): string {
  switch (status) {
    case "draft":
      return t("Draft");
    case "pending_review":
      return t("Waiting for review");
    case "active":
      return t("Active");
    case "update_pending":
      return t("Update waiting for review");
    case "rejected":
      return t("Needs changes");
  }
  return status;
}

function memberState(m: FamilyMember, familyStatus: FamilyView["status"], t: Translate): string {
  if (m.is_leader) return t("Leader");
  if (m.active) return t("Active");
  if (familyStatus === "draft" || familyStatus === "rejected") return t("Confirmed");
  return t("Pending");
}

// R1.11 — the refusal comes from the API's `code`, so the sentence is written
// in the reader's language instead of showing the server's English prose.
function errorText(ex: unknown, t: Translate, fallback: string): string {
  return failureMessage(ex, t, t(fallback));
}

// The Family card on /account. It is the only place family creation, invites
// and submission live (R15.1/R15.7) — no main-nav item, no separate page for
// the manager's own family controls.
export function FamilySettingsCard({ token }: { token: string }) {
  const { locale, t } = useT();
  const [fam, setFam] = useState<FamilyView | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [invite, setInvite] = useState<{ path: string; expires_at: string } | null>(null);
  const [copied, setCopied] = useState(false);

  async function load() {
    try {
      const res = await family(token);
      setFam(res.family);
      setError("");
    } catch (ex) {
      if (ex instanceof ApiAuthError) signOut();
      else setError(errorText(ex, t, "Could not load your family."));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    let alive = true;
    async function run() {
      try {
        const res = await family(token);
        if (alive) setFam(res.family);
      } catch (ex) {
        if (!alive) return;
        if (ex instanceof ApiAuthError) signOut();
        else setError(errorText(ex, t, "Could not load your family."));
      } finally {
        if (alive) setLoading(false);
      }
    }
    run();
    return () => {
      alive = false;
    };
  }, [token, t]);

  async function act(fn: () => Promise<void>) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await fn();
    } catch (ex) {
      setError(errorText(ex, t, "That family action failed."));
    } finally {
      setBusy(false);
    }
  }

  function create() {
    return act(async () => {
      const res = await createFamily(token);
      setFam(res.family);
      setNotice(t("Family created. Invite the accounts you want in it."));
    });
  }

  function makeInvite() {
    return act(async () => {
      const res = await generateFamilyInvite(token);
      setInvite(res.invite);
      setCopied(false);
      await load();
    });
  }

  function submit() {
    return act(async () => {
      const res = await submitFamily(token);
      setFam(res.family);
      setInvite(null);
      setNotice(t("Family submitted for admin review."));
    });
  }

  function submitUpdate() {
    return act(async () => {
      const res = await submitFamilyUpdate(token);
      setFam(res.family);
      setInvite(null);
      setNotice(t("Family update submitted for admin review."));
    });
  }

  function cancelFamily() {
    if (typeof window !== "undefined" && !window.confirm(t("Cancel this family? Every member will be free to join another family."))) {
      return;
    }
    return act(async () => {
      const res = await disbandFamily(token);
      setFam(null);
      setInvite(null);
      setNotice(res.message);
    });
  }

  function leave() {
    if (!fam) return;
    const isLeader = fam.is_manager;
    const famName = familyDisplayName(fam.leader_username, locale);
    const question = isLeader
      ? t("Leave and disband {family}? Every member will be freed and any pending review withdrawn.", { family: famName })
      : t("Leave {family}? The manager will no longer be able to register for you or mark you late or at the desk. Your registrations, Rank Points and history stay yours.", { family: famName });
    if (typeof window !== "undefined" && !window.confirm(question)) return;
    return act(async () => {
      const res = await leaveFamily(token);
      setFam(null);
      setInvite(null);
      setNotice(
        res.disbanded
          ? t("You left the family. It was disbanded and every member is free to join another family.")
          : t("You left the family."),
      );
    });
  }

  function removeMember(m: FamilyMember) {
    if (!fam) return;
    const question = t("Remove @{member} from {family}? They will lose family manager coverage. Their registrations, Rank Points and history stay theirs.", {
      member: m.username,
      family: familyDisplayName(fam.leader_username, locale),
    });
    if (typeof window !== "undefined" && !window.confirm(question)) return;
    return act(async () => {
      const res = await removeFamilyMember(token, m.user_id);
      setFam(res.family);
      setNotice(t("Member removed. Their manager coverage ended immediately."));
    });
  }

  async function copyInvite() {
    if (!invite || typeof window === "undefined") return;
    try {
      await navigator.clipboard.writeText(`${window.location.origin}${invite.path}`);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      /* the link is on screen and selectable */
    }
  }

  if (loading) {
    return (
      <section className="card">
        <h3 className="card-title">{t("Family")}</h3>
        <div className="skeleton" style={{ height: 38 }} />
      </section>
    );
  }

  if (!fam) {
    return (
      <section className="card">
        <h3 className="card-title">{t("Family")}</h3>
        <p className="muted">
          {t("A family lets one manager register and manage existing accounts — children, a spouse, or anyone in the household — without signing in and out of each account. Every member keeps their own username, Rank Points, match history and leaderboard row.")}
        </p>
        <p className="muted">
          {t("The family manager can only register members for events, cancel a registration the desk has not verified, and mark members arriving late or at the desk. They cannot sign in as a member, change a password or profile, or alter match results. Rank Points and rank are calculated from matches; no family setting edits them.")}
        </p>
        {error && <p className="alert alert--err">{error}</p>}
        {notice && <p className="alert alert--ok">{notice}</p>}
        <button className="btn btn--primary" disabled={busy} onClick={create}>
          {t(busy ? "Creating…" : "Create family")}
        </button>
      </section>
    );
  }

  const name = familyDisplayName(fam.leader_username, locale);

  return (
    <section className="card">
      <div className="between">
        <h3 className="card-title">{name}</h3>
        <div className="row" style={{ alignItems: "center" }}>
          {fam.is_manager && (
            <button className="btn btn--ghost btn--sm" onClick={load} disabled={busy}>
              {t("Refresh")}
            </button>
          )}
          <span className={`chip ${fam.status === "active" ? "chip--lime" : fam.status === "rejected" ? "chip--warn" : ""}`}>
            {familyStatusLabel(fam.status, t)}
          </span>
        </div>
      </div>
      <p className="muted">
        {t("Leader: @{leader}", { leader: fam.leader_username })} ·{" "}
        {t("{n} active", { n: fam.active_count })}
        {fam.pending_count > 0 ? ` · ${t("{n} pending", { n: fam.pending_count })}` : ""}
      </p>

      <ul className="family-members">
        {fam.members.map((m) => {
          const canRemove =
            fam.is_manager && !m.is_leader && fam.status !== "pending_review" && fam.status !== "update_pending";
          return (
            <li key={m.user_id}>
              <span>@{m.username}</span>
              <span className="row" style={{ alignItems: "center", gap: 6 }}>
                <span className="chip">{memberState(m, fam.status, t)}</span>
                {canRemove && (
                  <button className="btn btn--ghost btn--sm" disabled={busy} onClick={() => removeMember(m)}>
                    {t("Remove")}
                  </button>
                )}
              </span>
            </li>
          );
        })}
      </ul>

      {fam.admin_note && (
        <p className="alert alert--info">
          <strong>{t("Admin note:")}</strong> {fam.admin_note}
        </p>
      )}

      {error && <p className="alert alert--err">{error}</p>}
      {notice && <p className="alert alert--ok">{notice}</p>}

      {!fam.is_manager ? (
        <>
          <p className="muted">{t("Only the family manager can change this family.")}</p>
          {fam.status !== "update_pending" && (
            <button className="btn btn--ghost" disabled={busy} onClick={leave}>
              {t("Leave family")}
            </button>
          )}
        </>
      ) : fam.status === "pending_review" ? (
        <>
          <p className="alert alert--info" style={{ margin: 0 }}>
            {t("Waiting for an admin to review the family. Inviting and submitting are closed until they decide.")}
          </p>
          <button className="btn btn--ghost" style={{ marginTop: 12 }} disabled={busy} onClick={leave}>
            {t("Leave family")}
          </button>
        </>
      ) : fam.status === "update_pending" ? (
        <p className="alert alert--info" style={{ margin: 0 }}>
          {t("Waiting for an admin to review the family. Inviting and submitting are closed until they decide.")}
        </p>
      ) : (
        <>
          {fam.status === "rejected" && (
            <p className="alert alert--info">
              {t("The admin sent this family back. Invite or remove members as needed, then submit it again.")}
            </p>
          )}

          {(fam.can_invite || invite) && (
            <div className="family-invite">
              <div className="row" style={{ alignItems: "center", flexWrap: "wrap" }}>
                <button className="btn btn--primary btn--sm" disabled={busy} onClick={makeInvite}>
                  {t(fam.status === "active" ? "Add member" : "Generate invite link")}
                </button>
                {fam.invite_expires_at && !invite && (
                  <span className="muted">
                    {t("A link is live until {time}. Generating another replaces it.", {
                      time: fmtDateTime(fam.invite_expires_at, localeTag(locale)),
                    })}
                  </span>
                )}
              </div>
              {invite && (
                <div className="family-invite-link">
                  <p className="muted" style={{ marginBottom: 6 }}>
                    {t("Share this link with the account you want to add. It works once and expires {time}.", {
                      time: fmtDateTime(invite.expires_at, localeTag(locale)),
                    })}
                  </p>
                  <code className="family-token">{typeof window === "undefined" ? invite.path : `${window.location.origin}${invite.path}`}</code>
                  <div className="row">
                    <button className="btn btn--ghost btn--sm" onClick={copyInvite}>
                      {t(copied ? "Copied ✓" : "Copy link")}
                    </button>
                    <span className="muted">{t("The raw link is shown only now.")}</span>
                  </div>
                </div>
              )}
            </div>
          )}

          {(fam.status === "draft" || fam.status === "rejected") && (
            <div className="row" style={{ marginTop: 12, flexWrap: "wrap" }}>
              <button className="btn btn--primary" disabled={busy || !fam.can_submit} onClick={submit}>
                {t("Submit family for review")}
              </button>
              <button className="btn btn--ghost" disabled={busy} onClick={cancelFamily}>
                {t("Cancel family")}
              </button>
            </div>
          )}
          {(fam.status === "draft" || fam.status === "rejected") && !fam.can_submit && (
            <p className="muted">
              {t("Confirm at least one other member before submitting the family.")}
            </p>
          )}

          {fam.status === "active" && (
            <div className="row" style={{ marginTop: 12, flexWrap: "wrap" }}>
              <button className="btn btn--primary" disabled={busy || !fam.can_submit_update} onClick={submitUpdate}>
                {t("Submit family update")}
              </button>
              <button className="btn btn--ghost" disabled={busy} onClick={leave}>
                {t("Leave family")}
              </button>
            </div>
          )}
          {fam.status === "active" && fam.pending_count === 0 && (
            <p className="muted">
              {t("Accepted additions appear here as pending until you submit the family update.")}
            </p>
          )}
        </>
      )}
    </section>
  );
}

// A small link on an open event card (R15.7). The modal lists active members,
// disables rows already registered, and registers the selected set one call at
// a time so one failure does not hide the others.
export function RegisterFamilyButton(props: { token: string; eventId: string; onRegistered: () => void }) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const [fam, setFam] = useState<FamilyView | null>(null);
  const [regs, setRegs] = useState<RegistrationView[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [results, setResults] = useState<string[]>([]);

  async function load() {
    setLoading(true);
    setError("");
    try {
      const res = await familyRegistrations(props.token);
      setFam(res.family);
      setRegs(res.registrations);
      const registered = new Set(
        res.registrations
          .filter((r) => r.event.id === props.eventId && r.status !== "cancelled")
          .map((r) => r.owner_id),
      );
      const eligible = res.family.members.filter((m) => m.active && !registered.has(m.user_id));
      setSelected(new Set(eligible.map((m) => m.user_id)));
    } catch (ex) {
      setError(errorText(ex, t, "Could not load the family."));
    } finally {
      setLoading(false);
    }
  }

  function show() {
    setOpen(true);
    setResults([]);
    load();
  }

  const activeMembers = useMemo(() => (fam?.members ?? []).filter((m) => m.active), [fam]);
  const registered = useMemo(
    () =>
      new Set(
        regs
          .filter((r) => r.event.id === props.eventId && r.status !== "cancelled")
          .map((r) => r.owner_id),
      ),
    [regs, props.eventId],
  );
  const selectable = activeMembers.filter((m) => !registered.has(m.user_id));

  function toggle(id: string) {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  async function submit() {
    setBusy(true);
    setError("");
    setResults([]);
    const out: string[] = [];
    for (const member of activeMembers) {
      if (!selected.has(member.user_id)) continue;
      try {
        const res = await registerForEvent(props.token, props.eventId, member.user_id);
        out.push(`@${member.username}: ${res.message}`);
      } catch (ex) {
        out.push(`@${member.username}: ${errorText(ex, t, "registration failed")}`);
      }
    }
    setResults(out);
    setBusy(false);
    props.onRegistered();
    await load();
  }

  if (!open) {
    return (
      <button className="btn btn--ghost btn--sm" onClick={show}>
        {t("Register family…")}
      </button>
    );
  }

  return (
    <div className="family-modal-backdrop" role="presentation" onClick={() => setOpen(false)}>
      <div className="family-modal card" role="dialog" aria-modal="true" aria-label={t("Register family")}
        onClick={(e) => e.stopPropagation()}>
        <div className="between">
          <h3 className="card-title">{t("Register family")}</h3>
          <button className="btn btn--ghost btn--sm" onClick={() => setOpen(false)}>{t("Close")}</button>
        </div>
        {loading ? (
          <div className="skeleton" style={{ height: 64 }} />
        ) : (
          <>
            <p className="muted">
              {t("Choose who to register for this event. Already-registered accounts are disabled.")}
            </p>
            {activeMembers.length === 0 ? (
              <p className="empty">{t("No active family members yet.")}</p>
            ) : (
              <ul className="family-checklist">
                {activeMembers.map((m) => {
                  const done = registered.has(m.user_id);
                  return (
                    <li key={m.user_id}>
                      <label className={done ? "is-disabled" : ""}>
                        <input type="checkbox" checked={selected.has(m.user_id)} disabled={done || busy}
                          onChange={() => toggle(m.user_id)} />
                        <span>@{m.username}</span>
                        <span className="muted">{done ? t("Already registered") : m.is_leader ? t("You") : ""}</span>
                      </label>
                    </li>
                  );
                })}
              </ul>
            )}
            {selectable.length > 1 && (
              <button className="linkbtn" disabled={busy}
                onClick={() => setSelected(new Set(selectable.map((m) => m.user_id)))}>
                {t("Select all unregistered")}
              </button>
            )}
            {error && <p className="alert alert--err">{error}</p>}
            {results.length > 0 && (
              <ul className="family-results">
                {results.map((r, i) => <li key={i}>{r}</li>)}
              </ul>
            )}
            <div className="row" style={{ marginTop: 12 }}>
              <button className="btn btn--primary" disabled={busy || selected.size === 0} onClick={submit}>
                {t(busy ? "Registering…" : "Register selected")}
              </button>
              <button className="btn btn--ghost" disabled={busy} onClick={() => setOpen(false)}>
                {t("Done")}
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

// The one Family card above /me/registrations' normal cards (R15.7). It shows
// exactly one QR at a time and keeps late/at-desk/cancel in a checkbox sheet.
export function FamilyRegistrationsCard(props: { token: string; onChanged?: () => void }) {
  const { locale, t } = useT();
  const [fam, setFam] = useState<FamilyView | null>(null);
  const [regs, setRegs] = useState<RegistrationView[]>([]);
  const [selectedQR, setSelectedQR] = useState("");
  const [actionsOpen, setActionsOpen] = useState(false);
  const [selectedActions, setSelectedActions] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [results, setResults] = useState<string[]>([]);

  async function load() {
    try {
      const res = await familyRegistrations(props.token);
      setFam(res.family);
      setRegs(res.registrations);
      setError("");
    } catch (ex) {
      // A member or a player with no family simply has no Family card: the API
      // answers `family_manager_only`, which is not a message to show here.
      if (ex instanceof ApiAuthError) signOut();
      else if (!(ex instanceof ApiError && ex.code === "family_manager_only")) {
        setError(errorText(ex, t, "Could not load the family registrations."));
      }
    }
  }

  useEffect(() => {
    let alive = true;
    async function run() {
      try {
        const res = await familyRegistrations(props.token);
        if (!alive) return;
        setFam(res.family);
        setRegs(res.registrations);
      } catch (ex) {
        if (!alive) return;
        if (ex instanceof ApiAuthError) signOut();
      }
    }
    run();
    return () => {
      alive = false;
    };
  }, [props.token, t]);

  const memberRegs = useMemo(() => {
    if (!fam) return [];
    const active = new Set(fam.members.filter((m) => m.active).map((m) => m.user_id));
    return regs.filter((r) => active.has(r.owner_id) && r.status !== "cancelled");
  }, [fam, regs]);

  // The API also returns the manager's own rows; the Family card is about the
  // other active members, because the manager's card is below it.
  const managerId = fam?.members.find((m) => m.is_leader)?.user_id;
  const otherRegs = useMemo(
    () => memberRegs.filter((r) => r.owner_id !== managerId),
    [memberRegs, managerId],
  );
  const qrRegs = otherRegs.filter((r) => !!r.proof_code);
  const actionable = otherRegs.filter(
    (r) => r.can_mark_late || r.can_mark_at_desk || r.can_cancel,
  );

  if (!fam || !fam.is_manager || (fam.status !== "active" && fam.status !== "update_pending")) {
    return null;
  }

  const members = fam.members.filter((m) => m.active && !m.is_leader);
  if (members.length === 0) return null;
  // The current choice falls back to the first member when nothing is chosen
  // (or the chosen row just disappeared), so the card always renders at most
  // one QR without syncing state from an effect.
  const qrReg = qrRegs.find((r) => r.id === selectedQR) ?? qrRegs[0];
  const origin = typeof window === "undefined" ? "" : window.location.origin;

  function toggleAction(id: string) {
    setSelectedActions((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  async function runAction(kind: "late" | "desk" | "cancel") {
    setBusy(true);
    setError("");
    setResults([]);
    const out: string[] = [];
    for (const reg of otherRegs) {
      if (!selectedActions.has(reg.id)) continue;
      const who = `@${reg.owner_username ?? reg.username ?? ""} · ${reg.event.name}`;
      try {
        if (kind === "late") {
          if (!reg.can_mark_late) throw new Error(t("The late window is not open for this registration."));
          await markArrivingLate(props.token, reg.id);
          out.push(`${who}: ${t("marked arriving late")}`);
        } else if (kind === "desk") {
          if (!reg.can_mark_at_desk) throw new Error(t("The at-desk window is not open for this registration."));
          await markAtDesk(props.token, reg.id);
          out.push(`${who}: ${t("marked at the desk")}`);
        } else {
          if (!reg.can_cancel) throw new Error(t("Only an unconfirmed registration can be cancelled."));
          await cancelRegistration(props.token, reg.id);
          out.push(`${who}: ${t("registration cancelled")}`);
        }
      } catch (ex) {
        out.push(`${who}: ${errorText(ex, t, "action failed")}`);
      }
    }
    setResults(out);
    setSelectedActions(new Set());
    setBusy(false);
    props.onChanged?.();
    await load();
  }

  return (
    <section className="card family-card">
      <div className="between">
        <div>
          <h3 className="card-title">{familyDisplayName(fam.leader_username, locale)}</h3>
          <p className="muted">{t("Your active family members and their registrations.")}</p>
        </div>
        {actionable.length > 0 && (
          <button className="btn btn--ghost btn--sm" onClick={() => setActionsOpen((v) => !v)}>
            {t(actionsOpen ? "Close actions" : "Family actions")}
          </button>
        )}
      </div>

      <div className="family-member-regs">
        {members.map((m) => {
          const rows = otherRegs.filter((r) => r.owner_id === m.user_id);
          return (
            <div className="family-member-row" key={m.user_id}>
              <strong>@{m.username}</strong>
              {rows.length === 0 ? (
                <span className="muted">{t("No live registrations.")}</span>
              ) : (
                <span className="family-reg-states">
                  {rows.map((r) => (
                    <span className="chip" key={r.id}>
                      {r.event.name} · {t(statusLabel(r.status))}
                    </span>
                  ))}
                </span>
              )}
            </div>
          );
        })}
      </div>

      {qrRegs.length > 0 && (
        <div className="family-qr">
          <label className="field-label" htmlFor="family-qr-choice">{t("Show QR for")}</label>
          <select id="family-qr-choice" className="input" value={qrReg?.id ?? ""}
            onChange={(e) => setSelectedQR(e.target.value)}>
            {qrRegs.map((r) => (
              <option key={r.id} value={r.id}>
                {r.owner_username ?? r.username ?? t("Member")} · {r.event.name}
              </option>
            ))}
          </select>
          {qrReg && (
            <div className="qr-wrap">
              <div className="proof-name">{qrReg.owner_username ?? qrReg.username}</div>
              <div className="proof-code">{qrReg.proof_code}</div>
              {origin && (
                <div className="qr-box">
                  <QRCodeSVG value={`${origin}/scan?code=${qrReg.proof_code}`} size={128} level="M" />
                </div>
              )}
              <p className="muted">{qrReg.event.name} · {t("Show this at the desk.")}</p>
            </div>
          )}
        </div>
      )}

      {actionsOpen && actionable.length > 0 && (
        <div className="family-actions">
          <p className="muted">{t("Choose one or more members, then pick an action. Each result is reported separately.")}</p>
          <ul className="family-checklist">
            {actionable.map((r) => (
              <li key={r.id}>
                <label>
                  <input type="checkbox" checked={selectedActions.has(r.id)} disabled={busy}
                    onChange={() => toggleAction(r.id)} />
                  <span>@{r.owner_username ?? r.username} · {r.event.name}</span>
                  <span className="muted">
                    {[
                      r.can_mark_late ? t("late") : "",
                      r.can_mark_at_desk ? t("at desk") : "",
                      r.can_cancel ? t("cancel") : "",
                    ].filter(Boolean).join(" · ")}
                  </span>
                </label>
              </li>
            ))}
          </ul>
          <div className="row" style={{ flexWrap: "wrap" }}>
            <button className="btn btn--ghost btn--sm" disabled={busy || !hasAction(actionable, selectedActions, "late")}
              onClick={() => runAction("late")}>{t("I'm running late")}</button>
            <button className="btn btn--ghost btn--sm" disabled={busy || !hasAction(actionable, selectedActions, "desk")}
              onClick={() => runAction("desk")}>{t("I'm at the desk")}</button>
            <button className="btn btn--ghost btn--sm" disabled={busy || !hasAction(actionable, selectedActions, "cancel")}
              onClick={() => runAction("cancel")}>{t("Cancel registration")}</button>
          </div>
        </div>
      )}

      {error && <p className="alert alert--err">{error}</p>}
      {results.length > 0 && (
        <ul className="family-results">
          {results.map((r, i) => <li key={i}>{r}</li>)}
        </ul>
      )}
    </section>
  );
}

function hasAction(
  rows: RegistrationView[],
  selected: Set<string>,
  kind: "late" | "desk" | "cancel",
): boolean {
  return rows.some((r) => {
    if (!selected.has(r.id)) return false;
    if (kind === "late") return !!r.can_mark_late;
    if (kind === "desk") return !!r.can_mark_at_desk;
    return !!r.can_cancel;
  });
}

// Admin-only review (R15.4/R15.5). One family per card; there is deliberately
// no checkbox or approve-all across families.
export function AdminFamilyPanel({ token }: { token: string }) {
  const { locale, t } = useT();
  const [families, setFamilies] = useState<FamilyView[]>([]);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function load() {
    try {
      const res = await adminFamilies(token);
      setFamilies(res.families);
      setError("");
    } catch (ex) {
      if (ex instanceof ApiAuthError) signOut();
      else setError(errorText(ex, t, "Could not load family requests."));
    }
  }

  useEffect(() => {
    let alive = true;
    adminFamilies(token).then(
      (res) => { if (alive) setFamilies(res.families); },
      (ex) => {
        if (!alive) return;
        if (ex instanceof ApiAuthError) signOut();
        else setError(errorText(ex, t, "Could not load family requests."));
      },
    );
    return () => { alive = false; };
  }, [token, t]);

  async function decide(id: string, approve: boolean) {
    setBusy(id);
    setError("");
    setNotice("");
    try {
      const note = notes[id] ?? "";
      const res = approve ? await approveFamily(token, id, note) : await rejectFamily(token, id, note);
      setNotice(res.message);
      await load();
    } catch (ex) {
      setError(errorText(ex, t, "The family review action failed."));
    } finally {
      setBusy(null);
    }
  }

  if (families.length === 0 && !error) return null;

  return (
    <section>
      <div className="section-head" style={{ marginTop: 0 }}>
        <h2 className="h2">{t("Family requests ({n})", { n: families.length })}</h2>
        <button className="btn btn--ghost btn--sm" onClick={load}>{t("Refresh")}</button>
      </div>
      {error && <p className="alert alert--err">{error}</p>}
      {notice && <p className="alert alert--ok">{notice}</p>}
      <div className="card-grid">
        {families.map((f) => {
          const pending = f.members.filter((m) => !m.active);
          const shown = f.status === "update_pending" ? pending : f.members;
          return (
            <article className="card rise" key={f.id}>
              <div className="between">
                <h3 className="card-title">{familyDisplayName(f.leader_username, locale)}</h3>
                <span className="chip chip--warn">
                  {f.status === "update_pending" ? t("Update") : t("New family")}
                </span>
              </div>
              <p className="muted">
                {t("Leader: @{leader}", { leader: f.leader_username })}
                {f.submitted_at ? ` · ${t("Submitted {time}", { time: fmtDateTime(f.submitted_at, localeTag(locale)) })}` : ""}
              </p>
              <h4 className="card-subtitle">
                {f.status === "update_pending" ? t("Adds after approval") : t("Members")}
              </h4>
              <ul className="family-members">
                {shown.map((m) => (
                  <li key={m.user_id}>
                    <span>@{m.username}{m.is_leader ? ` · ${t("Leader")}` : ""}</span>
                    <span className="chip">
                      {f.status === "update_pending" ? t("Pending") : m.active ? t("Active") : t("Confirmed")}
                    </span>
                  </li>
                ))}
              </ul>
              <label className="field-label" htmlFor={`family-note-${f.id}`}>
                {t("Note for the leader")}
              </label>
              <textarea id={`family-note-${f.id}`} className="input" rows={2}
                placeholder={t("Required when rejecting")}
                value={notes[f.id] ?? ""}
                onChange={(e) => setNotes((prev) => ({ ...prev, [f.id]: e.target.value }))} />
              <div className="row" style={{ marginTop: 10, flexWrap: "wrap" }}>
                <button className="btn btn--primary btn--sm" disabled={busy === f.id}
                  onClick={() => decide(f.id, true)}>
                  {t("Approve family")}
                </button>
                <button className="btn btn--ghost btn--sm"
                  disabled={busy === f.id || !(notes[f.id] ?? "").trim()}
                  onClick={() => decide(f.id, false)}>
                  {t("Reject family")}
                </button>
              </div>
            </article>
          );
        })}
      </div>
    </section>
  );
}
