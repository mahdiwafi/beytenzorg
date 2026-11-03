"use client";

// Participant bey submission (R4) and the admin review queue (R5) live here so
// the dashboard stays readable. D18: beys are parts-only declarations and ONE
// photo of the whole deck is uploaded per registration. Every photo is
// authenticated: <img> cannot send the bearer token, so PhotoImg fetches the
// bytes and shows an object URL.

import { FormEvent, useEffect, useId, useMemo, useState } from "react";
import { QRCodeSVG } from "qrcode.react";
import {
  AdminQueue,
  AdminQueueFilter,
  AdminRegDetail,
  adminAddToBracket,
  adminConfirm,
  adminDeckPhoto,
  adminQueue,
  adminRecordBey,
  adminRegistration,
  adminRetake,
  authedImage,
  BeyParts,
  BeyView,
  CatalogPart,
  CheckinMark,
  deleteBey,
  EventView,
  gFormat,
  listCatalog,
  markArrivingLate,
  markAtDesk,
  myBeys,
  PartType,
  RegistrationView,
  submitBey,
  uploadDeckPhoto,
} from "@/lib/api";
import { localeTag, useT, type Translate } from "@/lib/i18n";
import { useBrowserValue } from "@/lib/scan";
import { dot, statusColor, statusLabel } from "@/lib/ui";

function editable(s: string) {
  return s === "registered" || s === "submitted";
}

export function StatusPill({ status }: { status: string }) {
  const { t } = useT();
  return (
    <span className="status" style={dot(statusColor(status))}>
      {t(statusLabel(status))}
    </span>
  );
}

export function PhotoImg({
  src,
  token,
  alt,
  radius = 8,
}: {
  src: string;
  token: string;
  alt: string;
  radius?: number;
}) {
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    let alive = true;
    authedImage(src, token)
      .then((u) => {
        if (alive) setUrl(u);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [src, token]);
  if (!url) {
    return <div style={{ width: "100%", maxWidth: 260, height: 160, background: "var(--surface-2)", borderRadius: radius }} />;
  }
  return (
    // eslint-disable-next-line @next/next/no-img-element -- authenticated bytes (bearer) can't go through next/image
    <img
      src={url}
      alt={alt}
      style={{ width: "100%", maxWidth: 260, borderRadius: radius, display: "block" }}
    />
  );
}

/* ------------------------------------------------------------------ */
/* Admin: the event's join link and QR (R2.4, D62)                     */
/* ------------------------------------------------------------------ */

// The join card the admin shares into the group chat on tournament morning: the
// link, a copy button, and the QR with the event's name on it (D62) so a player
// looking at a screenshot knows which tournament it opens. It lives here rather
// than in admin.tsx because this is the file that already carries the QR
// renderer (the same reason AdminReview does).
export function JoinShare({ ev }: { ev: EventView }) {
  const { t } = useT();
  // Browser-only, read the way /scan reads its code: the server snapshot is ""
  // so the first paint matches the server HTML, and the real origin appears
  // after hydration.
  const origin = useBrowserValue(() => window.location.origin);
  const [showing, setShowing] = useState(false);
  const [copied, setCopied] = useState(false);
  const link = `${origin}/join/${ev.join_code}`;

  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      // Clipboard blocked (insecure origin, denied permission): the link is on
      // screen and selectable, so say nothing rather than claim success.
    }
  }

  return (
    <div className="join-share">
      <p className="muted" style={{ margin: 0 }}>
        {t("Join link:")} <span className="tnum">{origin ? link : `/join/${ev.join_code}`}</span>
      </p>
      <div className="row">
        <button className="btn btn--ghost btn--sm" onClick={copy} disabled={!origin}>
          {copied ? t("Copied ✓") : t("Copy link")}
        </button>
        <button className="btn btn--ghost btn--sm" onClick={() => setShowing((v) => !v)}>
          {showing ? t("Hide join QR") : t("Show join QR")}
        </button>
        {origin && (
          <a className="btn btn--ghost btn--sm" href={link} target="_blank" rel="noreferrer">
            {t("Open ↗")}
          </a>
        )}
      </div>
      {showing && origin && (
        <div className="qr-wrap">
          {/* The name travels with the QR (D62): the shared image is a
              screenshot, and the code alone does not say which event it is. */}
          <div className="proof-name">{ev.name}</div>
          <div className="qr-box">
            <QRCodeSVG value={link} size={128} level="M" />
          </div>
          <p className="muted">{t("Share this as an image — the name is printed with the code.")}</p>
        </div>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Participant: declare their deck for one registration (R4, D18)      */
/* ------------------------------------------------------------------ */

export function ParticipantBeyCard({
  reg,
  token,
  onChanged,
  style,
}: {
  reg: RegistrationView;
  token: string;
  onChanged: () => Promise<void>;
  style?: React.CSSProperties;
}) {
  const { locale, t } = useT();
  const canEdit = editable(reg.status);
  // This card only ever renders for a signed-in visitor (the token comes from
  // localStorage), so it is never part of the server-rendered HTML and reading
  // window here cannot cause a hydration mismatch.
  const origin = typeof window === "undefined" ? "" : window.location.origin;
  const deck = Math.max(1, reg.event.deck_size || 1); // event G format
  const [catalog, setCatalog] = useState<CatalogPart[] | null>(null);
  const [beys, setBeys] = useState<BeyView[] | null>(null);
  const [hasDeckPhoto, setHasDeckPhoto] = useState(false);
  const [deckPhotoUrl, setDeckPhotoUrl] = useState("");
  // One row per bey still to declare, so a 3G (or 5G) deck shows every slot at
  // once instead of one form at a time (R4.4). Row text is held by index and
  // resolved to ids on submit; the row COUNT is derived from the deck below, so
  // there is no state to keep in sync (and no effect).
  const [slots, setSlots] = useState<Record<number, Slot>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // D99 — the participant's own late mark, separate from the deck's busy state.
  const [lateBusy, setLateBusy] = useState(false);
  const [lateErr, setLateErr] = useState("");
  // D107 — the arrival signal is its own press, with its own busy/error state.
  const [atDeskBusy, setAtDeskBusy] = useState(false);
  const [atDeskErr, setAtDeskErr] = useState("");
  // The deck is hidden by default while its value is being rethought (D58):
  // an empty deck list and "deck photo missing" read as chores, and nothing
  // about the event requires them. The toggle keeps the whole flow one click
  // away for players who do want their parts on record.
  const [deckOpen, setDeckOpen] = useState(false);
  const count = beys?.length ?? 0;
  const deckFull = beys !== null && count >= deck;
  // One row for each bey still missing, never fewer than one.
  const remaining = Math.max(1, deck - count);
  const rows = Array.from({ length: remaining }, (_, i) => slots[i] ?? emptySlot());

  async function load() {
    const res = await myBeys(token, reg.id);
    setBeys(res.beys);
    setHasDeckPhoto(res.has_deck_photo);
    setDeckPhotoUrl(res.deck_photo_url);
  }

  useEffect(() => {
    if (!canEdit) return;
    let alive = true;
    listCatalog()
      .then((res) => {
        if (alive) setCatalog(res.parts);
      })
      .catch(() => undefined);
    myBeys(token, reg.id)
      .then((res) => {
        if (!alive) return;
        setBeys(res.beys);
        setHasDeckPhoto(res.has_deck_photo);
        setDeckPhotoUrl(res.deck_photo_url);
      })
      .catch(() => setBeys([]));
    return () => {
      alive = false;
    };
  }, [canEdit, reg.id, token]);

  async function addBeys(e: FormEvent) {
    e.preventDefault();
    if (!catalog) return;
    // Every visible row must be either complete or empty; a half-filled row is a
    // mistake worth naming, not something to silently drop. What "complete"
    // means depends on the bey's line (D49), so buildBeyParts works it out.
    const ready: BeyParts[] = [];
    // A 3on3 deck is three beys with different parts (D51): track what this deck
    // already uses, starting with the beys already declared.
    const nameOf = (id: string) => catalog.find((p) => p.id === id)?.name ?? id;
    const used = new Map<string, string>();
    for (const b of beys ?? []) for (const id of beyViewIDs(b)) used.set(id, nameOf(id));
    for (let i = 0; i < rows.length; i++) {
      const s = rows[i];
      const any = [s.blade, s.chip, s.over, s.assist, s.ratchet, s.bit].some((v) => v.trim() !== "");
      if (!any) continue;
      const { parts, error } = buildBeyParts(s, catalog, count + i + 1, t);
      if (error || !parts) {
        setErr(error ?? t("Bey {n} is not ready to submit.", { n: count + i + 1 }));
        return;
      }
      const ids = Object.values(parts).filter((v): v is string => Boolean(v));
      const clash = ids.find((id) => used.has(id));
      if (clash) {
        setErr(t("Bey {n} repeats {part} — a part may only be used once in a deck.", { n: count + i + 1, part: used.get(clash) ?? "" }));
        return;
      }
      for (const id of ids) used.set(id, nameOf(id));
      ready.push(parts);
    }
    if (ready.length === 0) {
      setErr(t("Fill in at least one bey before submitting."));
      return;
    }
    setBusy(true);
    setErr("");
    try {
      // The API records one bey at a time, so a multi-slot submit is a short
      // sequence of requests; each one re-checks the composition server-side.
      for (const b of ready) await submitBey(token, reg.id, b);
      setSlots({});
      await load();
      await onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Submit failed"));
    } finally {
      setBusy(false);
    }
  }

  // One photo of the WHOLE deck is uploaded (D18) — never per bey.
  async function pickDeckPhoto(f: File | null) {
    if (!f) return;
    setBusy(true);
    setErr("");
    try {
      await uploadDeckPhoto(token, reg.id, f);
      await load();
      await onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Deck photo failed"));
    } finally {
      setBusy(false);
    }
  }

  // D99 — the one action a player can take for the desk on the event day.
  // onChanged reloads the list so the flag and the button disappear together.
  async function markLate() {
    setLateBusy(true);
    setLateErr("");
    try {
      await markArrivingLate(token, reg.id);
      await onChanged();
    } catch (ex) {
      setLateErr(ex instanceof Error ? ex.message : t("Could not mark you late"));
    } finally {
      setLateBusy(false);
    }
  }

  // D107 — the player tells the desk they have arrived. The server decides
  // whether the window is open; onChanged reloads the list so the button and
  // the confirmation note swap in one render.
  async function markAtDeskNow() {
    setAtDeskBusy(true);
    setAtDeskErr("");
    try {
      await markAtDesk(token, reg.id);
      await onChanged();
    } catch (ex) {
      setAtDeskErr(ex instanceof Error ? ex.message : t("Could not mark you at the desk"));
    } finally {
      setAtDeskBusy(false);
    }
  }

  async function remove(beyId: string) {
    setBusy(true);
    setErr("");
    try {
      await deleteBey(token, reg.id, beyId);
      await load();
      await onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Remove failed"));
    } finally {
      setBusy(false);
    }
  }

  // The deck is offered, never required (D58): these lines are an invitation to
  // finish it, not a list of things blocking the desk check.
  const deckReady = deckFull && hasDeckPhoto;
  const left = Math.max(0, deck - count);
  let hint = "";
  if (canEdit && beys !== null && !deckReady) {
    if (count >= deck) {
      hint = t("Deck parts full — add ONE photo of your whole deck if you want it on record.");
    } else if (!hasDeckPhoto) {
      hint = t("{count}/{deck} beys declared — fill the rest below, or leave them out: your deck is optional.", { count, deck });
    } else {
      hint =
        left === 1
          ? t("{count}/{deck} beys declared — declare your last bey below, or leave them out.", { count, deck })
          : t("{count}/{deck} beys declared — declare the other {n} beys below, or leave them out.", { count, deck, n: left });
    }
  }

  // Edits go through editSlot so the ratchet and bit fields stay paired when a
  // ratchet-integrated bit is involved (D49).
  const setSlot = (i: number, key: keyof Slot, v: string) =>
    setSlots((prev) => ({ ...prev, [i]: editSlot(prev[i] ?? emptySlot(), catalog, key, v) }));
  // A row counts as ready when it has every part its line asks for (D49).
  const filledRows = rows.filter((s) => requiredFields(s, catalog).every((k) => s[k].trim() !== "")).length;
  // Parts already spoken for in this deck: the declared beys plus the other rows
  // (D51). Each row's pickers hide them, so a repeat cannot be typed.
  const declaredIDs = (beys ?? []).flatMap(beyViewIDs);
  const takenForRow = (i: number) =>
    new Set([...declaredIDs, ...rows.flatMap((r, j) => (j === i ? [] : slotIDs(r, catalog)))]);

  // The event list links here as /me/registrations#registration-<id> (D83).
  // This card is loaded dynamically, so it mounts after the browser's own hash
  // scroll has already happened — bring it into view ourselves when its id is
  // the one the link asked for.
  useEffect(() => {
    if (typeof window === "undefined") return;
    if (window.location.hash !== `#registration-${reg.id}`) return;
    document.getElementById(`registration-${reg.id}`)?.scrollIntoView({ block: "start" });
  }, [reg.id]);

  return (
    <article id={`registration-${reg.id}`} className="card card--hover rise"
      style={{ ...style, scrollMarginTop: 90 }}>
      <div className="between">
        <div>
          <h3 className="card-title">{reg.event.name}</h3>
          <p className="muted">{new Date(reg.event.date).toLocaleString(localeTag(locale), { dateStyle: "medium", timeStyle: "short" })}</p>
          {/* D82 — the bracket linked to this event travels with the player's
              card, so they can open it from My registrations without going
              back to the event list. */}
          {reg.event.challonge_url && (
            <p className="muted" style={{ marginTop: 4 }}>
              <a className="link" href={reg.event.challonge_url} target="_blank" rel="noreferrer">
                {t("Bracket ↗")}
              </a>
            </p>
          )}
        </div>
        <StatusPill status={reg.status} />
      </div>

      {reg.proof_code ? (
        <div className="proof">
          {/* The desk QR is here from registration onward (D58, superseding
              D47): the deck is optional, so the deck cannot be what gates it —
              and this scan is how the desk check starts in the first place.
              Encoded as a link so the phone's own camera app reads it: no
              scanner, no permission prompt. */}
          <div className="kicker">{t("Your desk QR")}</div>
          {/* The QR is labelled with the name it stands for (D62): the desk
              check is "is this the right player?", and a code alone can't answer
              that — the admin sees the username above the code they scan. */}
          {reg.username && <div className="proof-name">{reg.username}</div>}
          <div className="proof-code">{reg.proof_code}</div>
          {origin && (
            <div className="qr-wrap">
              <div className="qr-box">
                <QRCodeSVG value={`${origin}/scan?code=${reg.proof_code}`} size={128} level="M" />
              </div>
              <p className="muted">
                {t("Show this at the desk — the desk scans it and your registration comes up for checking, with no queue searching.")}
              </p>
            </div>
          )}
        </div>
      ) : (
        <p className="muted">{t("This registration was cancelled.")}</p>
      )}

      {/* D107 — the player's own arrival signal. It is not a verification: the
          desk still presses a button and collects the fee at the table. */}
      {reg.at_desk && reg.status !== "cancelled" && (
        <p className="alert alert--ok" style={{ marginTop: 12 }}>
          <strong>{t("You're marked at the desk.")}</strong>{" "}
          {reg.checkin_mark === "verified"
            ? t("The desk has verified you.")
            : t("The desk sees you in the At desk filter. A person still verifies you at the table — this is not automatic, and the entry fee is collected there.")}
        </p>
      )}
      {reg.can_mark_at_desk && (
        <div style={{ marginTop: 12 }}>
          <button className="btn btn--primary" type="button" onClick={markAtDeskNow} disabled={atDeskBusy}>
            {atDeskBusy ? t("Marking…") : t("📍 I'm at the desk")}
          </button>
          <p className="muted" style={{ fontSize: 12.5, marginTop: 6 }}>
            {t("Only available from 2 hours before the event starts until 3 hours after. The desk sees your arrival without scanning your QR, but a person still verifies you and collects the entry fee at the table.")}
          </p>
          {atDeskErr && <p className="alert alert--err">{atDeskErr}</p>}
        </div>
      )}

      {/* D99 — the player's own late mark. The server decides whether it can
          be pressed at all; the UI only renders that answer. */}
      {reg.checkin_mark === "arriving_late" && (
        <p className="alert alert--info" style={{ marginTop: 12 }}>
          <strong>{t("You're marked arriving late.")}</strong>{" "}
          {t("Contact the admin/desk now so a person can verify it — the mark is not automatic. The desk sees it in the check-in queue; when you arrive they mark you Verified and collect the entry fee.")}
        </p>
      )}
      {reg.can_mark_late && (
        <div style={{ marginTop: 12 }}>
          <button className="btn btn--ghost" type="button" onClick={markLate} disabled={lateBusy}>
            {lateBusy ? t("Marking…") : t("🕒 I'm running late")}
          </button>
          <p className="muted" style={{ fontSize: 12.5, marginTop: 6 }}>
            {t("Only available on the event day. After you mark it, contact the admin/desk so a person can confirm it; checking in and paying still happen at the table.")}
          </p>
          {lateErr && <p className="alert alert--err">{lateErr}</p>}
        </div>
      )}

      <div style={{ marginTop: 14 }}>
        <button
          className="btn btn--ghost btn--sm"
          type="button"
          onClick={() => setDeckOpen((open) => !open)}
          aria-expanded={deckOpen}
        >
          {deckOpen ? t("Hide deck details") : t("Deck details (optional)")}
        </button>
        <p className="muted" style={{ fontSize: 12.5, marginTop: 6 }}>
          {t("Optional — you do not need to fill this in. Your registration and desk QR work without it.")}
        </p>
      </div>

      {deckOpen && (
        <>
      <p className="muted">
        {t("Format:")} <strong>{gFormat(deck)}</strong>
        {beys !== null && (
          <>
            {" "}· {t("{count}/{deck} beys declared", { count, deck })}
            {" · "}{hasDeckPhoto ? t("deck photo ✓") : t("deck photo missing")}
          </>
        )}
      </p>

      {/* What is left of the deck, while it can still change (R4/D58) — said as
          an invitation, because leaving it empty is a valid registration. */}
      {canEdit && beys !== null && !deckReady && (
        <p className="muted">
          {count === 0 && !hasDeckPhoto ? (
            <>
              {t("Declaring your deck is")} <strong>{t("optional")}</strong>{" "}
              {t("— if you want it on record, add your bey parts below and")}{" "}
              <strong>{t("one photo of your whole deck")}</strong>{" "}
              {deck === 1 ? t("(your single bey)") : t("(all {deck} beys laid out together)", { deck })}.
            </>
          ) : (
            hint
          )}
        </p>
      )}

      {beys && beys.length > 0 && (
        <div className="part-grid" style={{ marginTop: 4 }}>
          {beys.map((b, i) => (
            <div key={b.id} className="part-box" style={{ maxWidth: 230 }}>
              <div className="part-row">
                <span className="bey-badge">{i + 1}</span>
                <div>
                  <div className="part-name">
                    {beyTitle(catalog, b)}
                  </div>
                  <div className="part-sub">{beySubtitle(catalog, b)}</div>
                </div>
              </div>
              {b.source === "admin" && <div className="part-sub" style={{ marginTop: 4 }}>{t("recorded by admin")}</div>}
              <button className="btn btn--danger btn--sm" style={{ marginTop: 6 }}
                onClick={() => remove(b.id)} disabled={busy}>
                {t("Remove bey {n}", { n: i + 1 })}
              </button>
            </div>
          ))}
        </div>
      )}

      {hasDeckPhoto && (
        <div>
          <PhotoImg src={deckPhotoUrl} token={token} alt={t("Your deck ({format})", { format: gFormat(deck) })} />
        </div>
      )}
      {canEdit && (
        <label className="filebtn">
          {hasDeckPhoto
            ? t("📷 Replace deck photo")
            : t("📷 Upload photo of your whole deck (all beys together)")}
          <input
            type="file"
            accept="image/png,image/jpeg,image/gif,image/webp"
            capture="environment"
            style={{ display: "none" }}
            onChange={(e) => pickDeckPhoto(e.target.files?.[0] ?? null)}
          />
        </label>
      )}

      {canEdit && !deckFull && (
        <form onSubmit={addBeys} className="form">
          {rows.map((s, i) => {
            const { cx, expand, ratchetIntegrated, combinedBit } = shapeOf(s, catalog);
            return (
              <div key={i} className="bey-slot">
                <div className="kicker">
                  {t("Bey {n}", { n: count + i + 1 })}
                  <span className="bey-slot-note">
                    {cx
                      ? expand
                        ? t(" · CX Expand (takes an Over Blade)")
                        : t(" · CX")
                      : ratchetIntegrated || combinedBit
                        ? t(" · no ratchet needed")
                        : ""}
                  </span>
                </div>
                <BeyFields row={s} catalog={catalog} onEdit={(key, v) => setSlot(i, key, v)} taken={takenForRow(i)} />
              </div>
            );
          })}
          <button className="btn btn--primary" type="submit" disabled={busy || !catalog || filledRows === 0}>
            {busy
              ? t("Working…")
              : filledRows > 0
                ? t(filledRows === 1 ? "Add {n} bey" : "Add {n} beys", { n: filledRows }) +
                  (count === 0 ? t(" & submit deck") : "")
                : count === 0
                  ? deck === 1
                    ? t("Declare your bey")
                    : t("Declare all {deck} beys", { deck })
                  : t("Add the next bey")}
          </button>
        </form>
      )}
        </>
      )}
      {canEdit && err && <p className="alert alert--err">{err}</p>}
    </article>
  );
}

// One row of the deck form: the parts of a single bey, held as the labels typed
// into the pickers (resolved to ids on submit). Which fields are required
// depends on the blade — see shapeOf (D49).
type Slot = {
  blade: string;
  chip: string;
  over: string;
  assist: string;
  ratchet: string;
  bit: string;
};
const emptySlot = (): Slot => ({ blade: "", chip: "", over: "", assist: "", ratchet: "", bit: "" });

// The blade slot is filled by four different part types, so the picker mixes
// them and each option carries a suffix saying which line it belongs to (D49).
// A ratchet-integrated bit shows up in BOTH the ratchet and the bit list, so it
// says what it is wherever it is seen.
const BLADE_TYPES: PartType[] = ["blade", "main_blade", "metal_blade", "ratchet_blade"];
const PART_SUFFIX: Partial<Record<PartType, string>> = {
  main_blade: " · CX",
  metal_blade: " · CX Expand",
  ratchet_blade: " · no ratchet",
  ratchet_bit: " · ratchet+bit",
};
const partLabel = (p: CatalogPart) => p.name + (PART_SUFFIX[p.type] ?? "");
const isCXBlade = (t: PartType) => t === "main_blade" || t === "metal_blade";
const BIT_TYPES: PartType[] = ["bit", "ratchet_bit"];

// The Simple Type Ratchets — the wiki's "RBT" set (Category:RBT-Ratchets),
// mirrored from domain.simpleRatchets. Only ClockMirage needs one (D52).
const SIMPLE_RATCHETS = new Set(["3-85", "4-55", "7-55", "9-65", "M-85"]);

// Which part types each form field accepts. The lists are disjoint except for
// the ratchet-integrated bit, which is offered in both the Ratchet and Bit
// fields — so within one row the same part can only land in two fields when it
// is a ratchet-bit, which is intended.
const SLOT_TYPES: Record<keyof Slot, PartType[]> = {
  blade: BLADE_TYPES,
  chip: ["chip"],
  over: ["over_blade"],
  assist: ["assist_blade"],
  ratchet: ["ratchet", "ratchet_bit"],
  bit: BIT_TYPES,
};

// Every catalog id a declared bey occupies (a ratchet-bit is one part).
function beyViewIDs(b: BeyView): string[] {
  return [b.blade_id, b.chip_id, b.over_blade_id, b.assist_blade_id, b.ratchet_id, b.bit_id].filter(Boolean);
}

// Every id a form row resolves to, each once (a ratchet-bit in both fields is a
// single part).
function slotIDs(row: Slot, catalog: CatalogPart[] | null): string[] {
  const out = new Set<string>();
  for (const key of Object.keys(SLOT_TYPES) as (keyof Slot)[]) {
    const p = resolvePart(catalog ?? [], SLOT_TYPES[key], row[key]);
    if (p) out.add(p.id);
  }
  return [...out];
}

// What the parts typed so far make of this row. An unrecognised or empty blade
// falls back to the basic shape, so the required fields stay stable while the
// user is still typing.
function shapeOf(row: Slot, catalog: CatalogPart[] | null) {
  const c = catalog ?? [];
  const blade = resolvePart(c, BLADE_TYPES, row.blade);
  const bit = resolvePart(c, BIT_TYPES, row.bit);
  const cx = blade ? isCXBlade(blade.type) : false;
  return {
    blade,
    bit,
    cx,
    // An Over Blade only fits the Expand (Metal) main blades — the other CX
    // blades lock that slot.
    expand: blade?.type === "metal_blade",
    // Two-slot parts. A ratchet-integrated blade brings its own ratchet, and so
    // does a ratchet-integrated bit: needsRatchet is what the form asks for.
    ratchetIntegrated: blade?.type === "ratchet_blade",
    combinedBit: bit?.type === "ratchet_bit",
    needsRatchet: blade?.type !== "ratchet_blade" && bit?.type !== "ratchet_bit",
  };
}

// The slots a row must fill, once its shape is known.
function requiredFields(row: Slot, catalog: CatalogPart[] | null): (keyof Slot)[] {
  const { cx, needsRatchet } = shapeOf(row, catalog);
  return [
    "blade",
    "bit",
    ...(cx ? (["chip", "assist"] as (keyof Slot)[]) : []),
    ...(needsRatchet ? (["ratchet"] as (keyof Slot)[]) : []),
  ];
}

// Apply one field edit. A ratchet-integrated bit is a single part that fills
// both the ratchet and the bit, so picking it in either field fills the other,
// and changing either one back clears the pair (D49).
function editSlot(row: Slot, catalog: CatalogPart[] | null, key: keyof Slot, v: string): Slot {
  const next = { ...row, [key]: v };
  if (key === "ratchet" || key === "bit") {
    const other = key === "ratchet" ? "bit" : "ratchet";
    const combined = resolvePart(catalog ?? [], ["ratchet_bit"], v);
    if (combined) next[other] = partLabel(combined);
    else if (resolvePart(catalog ?? [], ["ratchet_bit"], next[other])) next[other] = "";
  }
  return next;
}

// Turn one row into the parts the API accepts, or the reason it cannot be sent
// yet. Shared by the participant deck form and the admin's record form, so both
// accept the same shapes — Basic, CX and ratchet-integrated beys (D49).
function buildBeyParts(
  row: Slot,
  catalog: CatalogPart[] | null,
  n: number,
  t: Translate,
): { parts?: BeyParts; error?: string } {
  const c = catalog ?? [];
  const missing = requiredFields(row, c).filter((k) => row[k].trim() === "");
  if (missing.length > 0) {
    return { error: t("Bey {n} is half filled in — pick every part for it, or clear the row.", { n }) };
  }
  const { blade, cx, expand, needsRatchet, combinedBit } = shapeOf(row, c);
  if (!blade) {
    return { error: t("Bey {n}: \"{part}\" is not in the blade list — pick one from the suggestions.", { n, part: row.blade.trim() }) };
  }
  const bit = resolvePart(c, BIT_TYPES, row.bit);
  if (!bit) {
    return { error: t("Bey {n}: \"{part}\" is not in the bit list — pick one from the suggestions.", { n, part: row.bit.trim() }) };
  }
  const parts: BeyParts = { blade_id: blade.id, bit_id: bit.id };
  if (cx) {
    const chip = resolvePart(c, ["chip"], row.chip);
    if (!chip) {
      return { error: t("Bey {n}: \"{part}\" is not in the chip list — pick one from the suggestions.", { n, part: row.chip.trim() }) };
    }
    const assist = resolvePart(c, ["assist_blade"], row.assist);
    if (!assist) {
      return { error: t("Bey {n}: \"{part}\" is not in the assist blade list — pick one from the suggestions.", { n, part: row.assist.trim() }) };
    }
    parts.chip_id = chip.id;
    parts.assist_blade_id = assist.id;
    // An Over Blade only fits an Expand blade. The field is disabled otherwise,
    // so anything typed there is stale and stays unsent; when the blade IS an
    // Expand one, a filled field has to be a real part.
    if (expand && row.over.trim()) {
      const over = resolvePart(c, ["over_blade"], row.over);
      if (!over) {
        return { error: t("Bey {n}: \"{part}\" is not in the over blade list — pick one from the suggestions.", { n, part: row.over.trim() }) };
      }
      parts.over_blade_id = over.id;
    }
  }
  // Which ratchet the bey ends up with: a ratchet-integrated bit brings its own,
  // so the bit alone fills both slots and no RatchetID is sent (D49).
  let ratchet: CatalogPart | null = null;
  if (combinedBit) {
    ratchet = bit;
  } else if (needsRatchet) {
    ratchet = resolvePart(c, ["ratchet", "ratchet_bit"], row.ratchet);
    if (!ratchet) {
      return { error: t("Bey {n}: \"{part}\" is not in the ratchet list — pick one from the suggestions.", { n, part: row.ratchet.trim() }) };
    }
    parts.ratchet_id = ratchet.id;
  }
  // ClockMirage mates only with a Simple Type Ratchet (D52) — checked here so
  // the message is instant, and again on the server.
  if (blade.name === "ClockMirage" && ratchet && !SIMPLE_RATCHETS.has(ratchet.name)) {
    return {
      error: t("Bey {n}: ClockMirage only takes a Simple Type Ratchet (3-85, 4-55, 7-55, 9-65, M-85), not {ratchet}.", { n, ratchet: ratchet.name }),
    };
  }
  return { parts };
}

// A declared bey read the way a player says it: chip + main blade, then the
// over blade, assist blade, ratchet and bit — skipping the slots the bey does
// not have (D49), so a Basic bey is just blade / ratchet / bit.
function beyPartNames(catalog: CatalogPart[] | null, b: BeyView): string[] {
  const name = (id: string) => (id ? catalog?.find((p) => p.id === id)?.name ?? id : "");
  return [b.chip_id, b.blade_id, b.over_blade_id, b.assist_blade_id, b.ratchet_id, b.bit_id]
    .map(name)
    .filter(Boolean);
}
// A CX bey leads with "Chip MainBlade"; everything else leads with the blade.
const beyTitle = (catalog: CatalogPart[] | null, b: BeyView) =>
  beyPartNames(catalog, b)
    .slice(0, b.chip_id ? 2 : 1)
    .join(" ");
const beySubtitle = (catalog: CatalogPart[] | null, b: BeyView) =>
  beyPartNames(catalog, b)
    .slice(b.chip_id ? 2 : 1)
    .join(" / ");

// A searchable part picker (R4.4). The catalog is ~250 Beyblade X parts, which is
// miserable to scan in a native <select>, so this is a plain <input list> backed
// by a <datalist>: typing filters, and the phone shows its own filtered picker.
// Options are sorted A→Z. The field holds the part NAME (that is what a datalist
// filters on) — the forms map it back to an id with resolvePart before POSTing.
function PartPicker({
  label,
  value,
  parts,
  onChange,
  placeholder,
  disabled,
}: {
  label: string;
  value: string;
  parts: CatalogPart[];
  onChange: (v: string) => void;
  placeholder?: string;
  disabled?: boolean;
}) {
  const { t } = useT();
  // React's useId can contain characters that are awkward in an id, so keep only
  // the safe ones — the datalist lookup is a plain string match on this value.
  const listId = "parts-" + useId().replace(/[^a-zA-Z0-9_-]/g, "");
  const sorted = useMemo(
    () => [...parts].sort((a, b) => partLabel(a).localeCompare(partLabel(b))),
    [parts],
  );
  return (
    <label className="field">
      {label}
      <input
        className="input"
        list={listId}
        value={value}
        disabled={disabled}
        placeholder={placeholder ?? t("Search…")}
        autoComplete="off"
        autoCorrect="off"
        spellCheck={false}
        onChange={(e) => onChange(e.target.value)}
      />
      <datalist id={listId}>
        {sorted.map((p) => (
          <option key={p.id} value={partLabel(p)} />
        ))}
      </datalist>
    </label>
  );
}

// Map what was typed in a PartPicker back to a catalog part, case-insensitively.
// Returns null when the text is not an exact part label, so the form can say so
// instead of silently posting a bogus id.
function resolvePart(parts: CatalogPart[], types: PartType[], typed: string): CatalogPart | null {
  const t = typed.trim().toLowerCase();
  if (!t) return null;
  return parts.find((p) => types.includes(p.type) && partLabel(p).toLowerCase() === t) ?? null;
}

// The pickers for one bey. Shared by the participant deck form and the admin's
// record form so both can enter every line (D49). A ratchet-integrated bit
// appears in BOTH the Ratchet and Bit lists; the two fields are paired by
// editSlot, so choosing it in either fills the other and changing either one
// clears the pair.
function BeyFields({
  row,
  catalog,
  onEdit,
  taken,
}: {
  row: Slot;
  catalog: CatalogPart[] | null;
  onEdit: (key: keyof Slot, v: string) => void;
  // Parts already used elsewhere in this deck (other rows + declared beys).
  // They are dropped from every picker — D51: a part may not repeat in a deck.
  taken?: Set<string>;
}) {
  const { t } = useT();
  const { cx, expand, ratchetIntegrated } = shapeOf(row, catalog);
  const byType = (...types: PartType[]) =>
    (catalog ?? []).filter((p) => types.includes(p.type) && !taken?.has(p.id));
  // ClockMirage takes only a Simple Type Ratchet (D52): its Ratchet picker shows
  // just that set, and its Bit picker drops the ratchet-integrated bits, which
  // would bring a standard ratchet of their own.
  const clockMirage = row.blade.trim().toLowerCase() === "clockmirage";
  const ratchetParts = byType("ratchet", "ratchet_bit").filter((p) => !clockMirage || SIMPLE_RATCHETS.has(p.name));
  const bitParts = byType("bit", "ratchet_bit").filter((p) => !clockMirage || p.type !== "ratchet_bit");
  return (
    <div className="row">
      <PartPicker
        label={t("Blade / main blade")}
        value={row.blade}
        parts={byType(...BLADE_TYPES)}
        onChange={(v) => onEdit("blade", v)}
        placeholder={t("Search, e.g. DranSword or Blitz")}
      />
      {cx && (
        <>
          <PartPicker label={t("Chip")} value={row.chip} parts={byType("chip")} onChange={(v) => onEdit("chip", v)} />
          {/* An Over Blade only fits a CX Expand (Metal) main blade, so a plain
              CX blade locks this slot (D49). */}
          <PartPicker
            label={t("Over blade")}
            value={row.over}
            parts={byType("over_blade")}
            onChange={(v) => onEdit("over", v)}
            disabled={!expand}
            placeholder={expand ? t("Search (optional)") : t("Expand blades only")}
          />
          <PartPicker
            label={t("Assist blade")}
            value={row.assist}
            parts={byType("assist_blade")}
            onChange={(v) => onEdit("assist", v)}
          />
        </>
      )}
      {/* A ratchet-integrated blade has no ratchet at all, so the field goes
          away; otherwise it stays visible even when a ratchet-integrated bit
          filled it, so the auto-filled pair is on screen. */}
      {!ratchetIntegrated && (
        <PartPicker
          label={clockMirage ? t("Ratchet (Simple Type only)") : t("Ratchet")}
          value={row.ratchet}
          parts={ratchetParts}
          onChange={(v) => onEdit("ratchet", v)}
        />
      )}
      <PartPicker label={t("Bit")} value={row.bit} parts={bitParts} onChange={(v) => onEdit("bit", v)} />
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Admin: per-event review queue (R5)                                  */
/* ------------------------------------------------------------------ */

export function AdminReview({
  token,
  eventId,
  initialRegistrationId,
  initialDetail,
  closeLabel,
  onClose,
}: {
  token: string;
  eventId: string;
  // R5.5 — a scanned QR opens that registration straight away.
  initialRegistrationId?: string;
  // The desk-lookup response, if there was one: rendered immediately so the
  // admin does not wait on the queue + detail fetches to see the player.
  initialDetail?: AdminRegDetail;
  closeLabel?: string;
  onClose: () => void;
}) {
  const { t } = useT();
  const [queue, setQueue] = useState<AdminQueue | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(
    initialDetail?.id ?? initialRegistrationId ?? null,
  );
  const [detail, setDetail] = useState<AdminRegDetail | null>(initialDetail ?? null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [note, setNote] = useState("");
  // R5.6/D100 — the chase list: all players still marked Arriving Late, or
  // only the self-marked ones the desk still has to verify.
  const [queueFilter, setQueueFilter] = useState<AdminQueueFilter | "">("");
  // D105 — the search box. `searchInput` is what is typed; `query` is what the
  // server has been asked for (submitted with the button or Enter), so typing
  // does not fire a request per keystroke.
  const [searchInput, setSearchInput] = useState("");
  const [query, setQuery] = useState("");
  // D97 — the deck is optional at the desk too (D58): this is the id of the
  // registration whose photo/parts panel is open. Keyed by registration, so
  // moving to another player collapses it again.
  const [deckOpenId, setDeckOpenId] = useState<string | null>(null);

  async function refreshQueue() {
    try {
      const q = await adminQueue(token, eventId, queueFilter || undefined, query || undefined);
      setQueue(q);
      setNotice("");
      setSelectedId((prev) => (prev && q.registrations.some((r) => r.id === prev) ? prev : null));
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : t("Failed to load queue"));
    }
  }

  async function open(id: string) {
    setSelectedId(id);
    setNotice("");
    setNote("");
    try {
      const res = await adminRegistration(token, id);
      setDetail(res.registration);
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : t("Failed to load registration"));
    }
  }

  async function refreshDetailAndQueue() {
    if (selectedId) {
      const res = await adminRegistration(token, selectedId);
      setDetail(res.registration);
    }
    await refreshQueue();
  }

  // R5.2/D55 — the desk press. Both marks verify and put the player in the
  // bracket; only Verified settles the fee (D102). The mark only upgrades
  // (R5.3).
  async function confirm(mark: CheckinMark) {
    if (!selectedId) return;
    setBusy(true);
    setNotice("");
    try {
      const res = await adminConfirm(token, selectedId, mark);
      setNotice(res.message);
      await refreshDetailAndQueue();
    } catch (ex) {
      // A 502 here means the player *is* verified but the Challonge add failed
      // (AC-R6.3): the message says so, and the event-card sync retries it.
      setNotice(ex instanceof Error ? ex.message : t("Confirm failed"));
      await refreshDetailAndQueue().catch(() => {});
    } finally {
      setBusy(false);
    }
  }

  async function retake() {
    if (!selectedId) return;
    setBusy(true);
    setNotice("");
    try {
      await adminRetake(token, selectedId, note);
      setNote("");
      setNotice(t("Retake requested — participant was asked to re-upload the deck photo."));
      await refreshDetailAndQueue();
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : t("Retake failed"));
    } finally {
      setBusy(false);
    }
  }

  // R6: add the confirmed registration to the event's Challonge bracket
  // (auto-creating the two-stage bracket if the event has none). On failure the
  // registration stays confirmed and the admin can press the button again.
  async function addToBracket() {
    if (!selectedId) return;
    setBusy(true);
    setNotice("");
    try {
      const res = await adminAddToBracket(token, selectedId);
      setNotice(res.message);
      await refreshDetailAndQueue();
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : t("Add to bracket failed"));
    } finally {
      setBusy(false);
    }
  }

  // D105 — search by username or proof code. A search is event-wide: an active
  // state chip would hide the very person the desk is looking for, so
  // submitting a term clears the filter. An empty term clears the search.
  function submitSearch(e: FormEvent) {
    e.preventDefault();
    const next = searchInput.trim();
    if (next) setQueueFilter("");
    setQuery(next);
  }

  useEffect(() => {
    let alive = true;
    adminQueue(token, eventId, queueFilter || undefined, query || undefined)
      .then((q) => {
        if (!alive) return;
        setQueue(q);
        setNotice("");
        // A scanned QR (R5.5) says exactly who the admin is standing in front
        // of, so open that registration instead of making them hunt the queue.
        // (Skipped while filtered or searching — the scan target may not be in
        // the visible subset.)
        const focus = !queueFilter && !query &&
          q.registrations.some((r) => r.id === initialRegistrationId)
          ? initialRegistrationId!
          : null;
        if (focus) {
          setSelectedId(focus);
          setNote("");
          // The scan already handed us this registration's full detail, so only
          // fetch it when we do not have it (e.g. opening the panel by hand).
          if (initialDetail?.id === focus) return;
          return adminRegistration(token, focus).then((res) => {
            if (alive) setDetail(res.registration);
          });
        }
        setSelectedId((prev) => (prev && q.registrations.some((r) => r.id === prev) ? prev : null));
      })
      .catch((ex) => {
        if (alive) setNotice(ex instanceof Error ? ex.message : t("Failed to load queue"));
      });
    return () => {
      alive = false;
    };
  }, [eventId, token, queueFilter, query, initialRegistrationId, initialDetail, t]);

  const ev = queue?.event;
  const rows = queue?.registrations ?? [];
  const deck = Math.max(1, ev?.deck_size ?? 1);
  // Counts are exact only while neither a filter nor a search is active (the
  // server returns just that subset), so narrowed views label the buttons
  // without a count.
  const countsKnown = queueFilter === "" && query === "";
  const lateCount = rows.filter((r) => r.arriving_late && !r.self_late).length;
  const selfLateCount = rows.filter((r) => r.self_late).length;
  // D107 — the server derives the working set: arrived and not yet Verified.
  // A row stays flagged `at_desk` after verification as an arrival record.
  const awaitingDeskCount = rows.filter((r) => r.awaiting_desk).length;
  const acceptedCount = rows.filter(
    (r) => r.status === "confirmed" || r.status === "added_to_bracket",
  ).length;
  const pendingCount = rows.filter(
    (r) => r.status === "registered" || r.status === "submitted",
  ).length;
  const deckOpen = detail !== null && deckOpenId === detail.id;

  return (
    <section className="panel panel--cream rise" style={{ marginTop: 14 }}>
      <div className="between">
        <h2 className="h3">
          {t("Review registrations")}{ev ? ` · ${ev.name}` : ""}
          {ev ? <span className="muted" style={{ fontWeight: 400 }}> ({gFormat(ev.deck_size)})</span> : null}
        </h2>
        <button className="btn btn--ghost btn--sm" onClick={() => { onClose(); }}>
          {closeLabel ?? t("Close review")}
        </button>
      </div>
      {/* D105 — find the person in front of the desk by the name on their
          screen or the code on their card, regardless of which state chip was
          active. Submitted on Enter or the button so typing costs no requests. */}
      <form className="row" style={{ marginTop: 8 }} onSubmit={submitSearch}>
        <input
          className="input"
          style={{ maxWidth: 320 }}
          value={searchInput}
          onChange={(e) => setSearchInput(e.target.value)}
          placeholder={t("Search username or registration code")}
          aria-label={t("Search username or registration code")}
        />
        <button className="btn btn--ghost btn--sm" type="submit">🔍 {t("Search")}</button>
        {query && (
          <button
            className="btn btn--ghost btn--sm"
            type="button"
            onClick={() => { setSearchInput(""); setQuery(""); }}
          >
            {t("Clear search")}
          </button>
        )}
      </form>
      <div className="row" style={{ marginTop: 8 }}>
        <button className="btn btn--ghost btn--sm" onClick={refreshQueue}>{t("Refresh queue")}</button>
        {/* R5.6/D103 — the four working sets the desk actually acts on: its own
            late mark, the self-marks still awaiting a press, the players it has
            accepted, and the ones nobody has touched yet. The unfiltered queue
            already lists late players first, so these are "and only these". */}
        <button
          className={`btn btn--sm ${queueFilter === "late" ? "btn--primary" : "btn--ghost"}`}
          onClick={() => setQueueFilter((v) => (v === "late" ? "" : "late"))}
        >
          🕒 {queueFilter === "late"
            ? t("Showing Late")
            : t("Late") + (countsKnown && lateCount ? ` (${lateCount})` : "")}
        </button>
        <button
          className={`btn btn--sm ${queueFilter === "self_late" ? "btn--primary" : "btn--ghost"}`}
          onClick={() => setQueueFilter((v) => (v === "self_late" ? "" : "self_late"))}
        >
          ⏳ {queueFilter === "self_late"
            ? t("Showing Late Self-Mark")
            : t("Late Self-Mark") + (countsKnown && selfLateCount ? ` (${selfLateCount})` : "")}
        </button>
        {/* D107 — the players who told the app they are here, so the desk can
            work the room without scanning each QR. Ordered by arrival time. */}
        <button
          className={`btn btn--sm ${queueFilter === "at_desk" ? "btn--primary" : "btn--ghost"}`}
          onClick={() => setQueueFilter((v) => (v === "at_desk" ? "" : "at_desk"))}
        >
          📍 {queueFilter === "at_desk"
            ? t("Showing At desk")
            : t("At desk") + (countsKnown && awaitingDeskCount ? ` (${awaitingDeskCount})` : "")}
        </button>
        <button
          className={`btn btn--sm ${queueFilter === "accepted" ? "btn--primary" : "btn--ghost"}`}
          onClick={() => setQueueFilter((v) => (v === "accepted" ? "" : "accepted"))}
        >
          ✅ {queueFilter === "accepted"
            ? t("Showing confirmed / in bracket")
            : t("Confirmed / in bracket") + (countsKnown && acceptedCount ? ` (${acceptedCount})` : "")}
        </button>
        <button
          className={`btn btn--sm ${queueFilter === "pending" ? "btn--primary" : "btn--ghost"}`}
          onClick={() => setQueueFilter((v) => (v === "pending" ? "" : "pending"))}
        >
          📝 {queueFilter === "pending"
            ? t("Showing unconfirmed / registered")
            : t("Unconfirmed / registered") + (countsKnown && pendingCount ? ` (${pendingCount})` : "")}
        </button>
      </div>
      {notice && <p className="alert alert--ok" style={{ marginTop: 10 }}>{notice}</p>}
      {queue && rows.length === 0 && (
        <p className="muted" style={{ marginTop: 10 }}>
          {query
            ? t('No registration matches "{query}".', { query })
            : queueFilter === "late"
              ? t("No late players marked by the desk.")
              : queueFilter === "self_late"
                ? t("No self-marked late players are waiting for verification.")
                : queueFilter === "at_desk"
                  ? t("No players are waiting at the desk.")
                  : queueFilter === "accepted"
                    ? t("No one has been confirmed yet.")
                    : queueFilter === "pending"
                      ? t("No unconfirmed registrations.")
                      : t("No registrations yet.")}
        </p>
      )}

      <div className="review-grid">
        <div>
          <h3 className="card-title" style={{ marginBottom: 8 }}>{t("Participants")}</h3>
          {rows.map((r) => (
            <button
              key={r.id}
              onClick={() => open(r.id)}
              className={`queue-item${selectedId === r.id ? " is-active" : ""}`}
            >
              <div className="queue-who">
                <div style={{ fontWeight: 700 }}>{r.username}</div>
                {/* D91 — email is superadmin-only; a desk session receives
                    no email field, so this line simply does not render. */}
                {r.email && <div className="muted">{r.email}</div>}
              </div>
              {/* Who has not turned up yet, at a glance (D55). A self-mark
                  still needs a press, so it gets its own, stronger label
                  (D100) — the desk should not read it as already handled. */}
              {r.self_late
                ? <span className="chip chip--warn">{t("Late Self-Mark")}</span>
                : r.arriving_late && <span className="chip chip--warn">{t("Late")}</span>}
              {r.at_desk && <span className="chip chip--lime">{t("At desk")}</span>}
              <StatusPill status={r.status} />
              <span className="queue-meta muted">
                {r.has_photo ? `📷 ${r.bey_count}/${deck}` : t("no photo · {count}/{deck}", { count: r.bey_count, deck })}
              </span>
            </button>
          ))}
        </div>

        {detail && (
          <div className="card review-detail">
            <div className="between">
              <div>
                <h3 className="h3" style={{ margin: 0 }}>{detail.username}</h3>
                {detail.email && <p className="muted">{detail.email}</p>}
              </div>
              <StatusPill status={detail.status} />
            </div>
            <p className="muted">
              {t("Proof code:")} <strong className="tnum" style={{ letterSpacing: 1 }}>{detail.proof_code}</strong>
              {/* The mark the desk left (D55) — who still has not turned up. */}
              {detail.mark === "verified" && <span className="chip chip--lime" style={{ marginLeft: 8 }}>{t("Verified at desk")}</span>}
              {detail.self_late
                ? <span className="chip chip--warn" style={{ marginLeft: 8 }}>{t("Late Self-Mark")}</span>
                : detail.arriving_late && <span className="chip chip--warn" style={{ marginLeft: 8 }}>{t("Arriving late")}</span>}
              {detail.at_desk && <span className="chip chip--lime" style={{ marginLeft: 8 }}>{t("At desk")}</span>}
            </p>
            {detail.awaiting_desk && (
              <p className="alert alert--info">
                {t("The player pressed I'm at the desk. That is an arrival signal, not a check-in: press Verified or Arriving late and collect the entry fee when they reach the table.")}
              </p>
            )}
            <p className="muted">
              {t("Format:")} <strong>{gFormat(deck)}</strong>
            </p>
            {detail.admin_note && (
              <p className="alert alert--err">
                {t("Admin note: {note}", { note: detail.admin_note })}
              </p>
            )}
            {detail.self_late && (
              <p className="alert alert--info">
                {t("The player marked themselves late. They are not verified yet, so they are not paid and not in the Challonge bracket. Press Verified or Arriving late when they reach the desk — that press verifies them and adds them to the linked bracket automatically. Arriving late still leaves the fee due on arrival.")}
              </p>
            )}
            {detail.arriving_late && !detail.self_late && !detail.paid && (
              <p className="alert alert--info">
                {t("Verified as arriving late: in the Challonge bracket as (OTW), entry fee still due at the desk. Press Verified when they arrive and pay — that marks the fee paid and removes (OTW).")}
              </p>
            )}

            {/* D97 — the deck is optional at the desk too (D58): its photo and
                bey parts sit behind a toggle instead of reading as check-in
                chores. The panel is keyed to the open registration, so moving
                to another player collapses it again. */}
            <div style={{ marginTop: 10 }}>
              <button
                className="btn btn--ghost btn--sm"
                type="button"
                onClick={() => setDeckOpenId(deckOpen ? null : detail.id)}
                aria-expanded={deckOpen}
              >
                {deckOpen ? t("Hide deck details") : t("Deck details (optional)")}
              </button>
              <p className="muted" style={{ fontSize: 12.5, marginTop: 6 }}>
                {t("Optional — the desk can verify the player without a deck photo or bey parts.")}
              </p>
            </div>

            {deckOpen && (
              <>
                <p className="muted">
                  {t("{count}/{deck} beys declared", { count: detail.beys.length, deck })} ·{" "}
                  {detail.has_deck_photo ? t("deck photo ✓") : t("deck photo missing")}
                </p>

                {/* The single deck photo (D18). */}
                {detail.has_deck_photo ? (
                  <div style={{ margin: "8px 0" }}>
                    <PhotoImg src={detail.deck_photo_url} token={token} alt={t("Deck of {name}", { name: detail.username })} />
                  </div>
                ) : (
                  editable(detail.status) && (
                    <AdminDeckPhotoForm token={token} regId={detail.id} onDone={refreshDetailAndQueue} />
                  )
                )}

                {/* Declared bey parts */}
                {detail.beys.length === 0 ? (
                  <p className="muted">{t("No bey parts declared yet.")}</p>
                ) : (
                  <div className="part-grid" style={{ margin: "8px 0" }}>
                    {detail.beys.map((b, i) => (
                      <div key={b.id} className="part-box">
                        <div className="part-name">
                          {t("Bey {n}", { n: i + 1 })}{" "}
                          <span className="part-sub">{b.source === "admin" ? t("· by admin") : t("· by player")}</span>
                        </div>
                        <div style={{ fontSize: 13, marginTop: 3 }}>
                          <strong>{[b.chip_name, b.blade_name].filter(Boolean).join(" ")}</strong>
                          <div className="part-sub">
                            {[b.over_blade_name, b.assist_blade_name, b.ratchet_name, b.bit_name]
                              .filter(Boolean)
                              .join(" / ")}
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                )}

                {editable(detail.status) && (
                  <>
                    {detail.beys.length < deck && (
                      <AdminAddBeyForm
                        token={token}
                        regId={detail.id}
                        onDone={refreshDetailAndQueue}
                        taken={new Set(detail.beys.flatMap(beyViewIDs))}
                      />
                    )}
                    <div className="row" style={{ marginTop: 8 }}>
                      <input
                        className="input"
                        placeholder={t("Retake note (optional)")}
                        value={note}
                        onChange={(e) => setNote(e.target.value)}
                      />
                      <button className="btn btn--ghost" onClick={retake} disabled={busy}>
                        {t("Request retake")}
                      </button>
                    </div>
                  </>
                )}
              </>
            )}

            {editable(detail.status) && (
              <>
                {/* The desk verifies whoever is standing in front of it: the
                    deck is optional (D58), so a missing bey or a missing photo
                    never blocks either button. Both verify and add the player
                    to the bracket; the first also settles the fee, the second
                    says the player is not here yet and pays on arrival
                    (D55/D102). */}
                <div className="row" style={{ marginTop: 8 }}>
                  <button className="btn btn--primary" onClick={() => confirm("verified")} disabled={busy}>
                    {busy ? t("Working…") : t("✓ Verified — at the table")}
                  </button>
                  <button className="btn btn--ghost" onClick={() => confirm("arriving_late")} disabled={busy}>
                    🕒 {t("Arriving late")}
                  </button>
                </div>
                <p className="muted">
                  {t("Both buttons verify the player and add them to the linked bracket automatically — Sync players to bracket is only the catch-up. Verified means they are at the table and the fee is paid. Arriving late adds (OTW) and leaves the fee due: press Verified when they arrive and pay, which marks it paid and takes (OTW) off.")}
                </p>
              </>
            )}
            {/* R5.3 — the late list empties one player at a time: a player
                verified as Arriving Late who turns up is re-scanned and marked
                Verified, with no second Challonge participant created. */}
            {!editable(detail.status) && detail.arriving_late && (
              <div className="row" style={{ marginTop: 8 }}>
                <button className="btn btn--primary" onClick={() => confirm("verified")} disabled={busy}>
                  {busy ? t("Working…") : t("✓ They arrived — mark Verified")}
                </button>
              </div>
            )}
            {detail.status === "confirmed" && (
              <div className="bracket-box">
                <p className="alert alert--ok" style={{ margin: 0 }}>
                  {detail.mark === "arriving_late" ? t("Arriving late ✓") : t("Verified ✓")}{" "}
                  {detail.paid ? t("— payment marked paid.") : t("— the fee is still due at the desk.")}
                  {detail.event.challonge_url
                    ? t(" Not in the bracket yet.")
                    : t(" No bracket is linked to this event yet.")}
                </p>
                {detail.event.challonge_url && (
                  <>
                    <button className="btn btn--primary" onClick={addToBracket} disabled={busy}>
                      {busy ? t("Working…") : t("＋ Add to Challonge bracket")}
                    </button>
                    <p className="muted">
                      {t("Only needed when the automatic add failed or the player was confirmed before a bracket was linked. Sync players to bracket catches up the whole event.")}
                    </p>
                  </>
                )}
                {detail.event.challonge_url ? (
                  <p className="muted">
                    <a className="link" href={detail.event.challonge_url} target="_blank" rel="noreferrer">
                      {t("Open the event's bracket ↗")}
                    </a>
                  </p>
                ) : (
                  <p className="muted">{t("Build it in the club's Challonge community, then add its URL with Edit event on /admin — the event-card sync then adds everyone verified.")}</p>
                )}
              </div>
            )}
            {detail.status === "added_to_bracket" && (
              <div className="bracket-box">
                <p className="alert alert--ok" style={{ margin: 0 }}>{t("✓ In the Challonge bracket.")}</p>
                {detail.event.challonge_url && (
                  <p className="muted">
                    <a className="link" href={detail.event.challonge_url} target="_blank" rel="noreferrer">
                      {t("Open the bracket ↗")}
                    </a>
                  </p>
                )}
              </div>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

// Admin records a missing bey's parts on their own device (R5.2, D18).
function AdminAddBeyForm({
  token,
  regId,
  onDone,
  taken,
}: {
  token: string;
  regId: string;
  onDone: () => Promise<void>;
  // Parts already on the deck — the admin's pickers hide them too (D51).
  taken?: Set<string>;
}) {
  const { t } = useT();
  const [catalog, setCatalog] = useState<CatalogPart[] | null>(null);
  // The admin gets the same row as a participant: any line, any shape (D49).
  const [row, setRow] = useState<Slot>(emptySlot());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    listCatalog()
      .then((res) => setCatalog(res.parts))
      .catch(() => undefined);
  }, []);

  const edit = (key: keyof Slot, v: string) => setRow((prev) => editSlot(prev, catalog, key, v));
  const blank = !Object.values(row).some((v) => v.trim() !== "");

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!catalog) return;
    const { parts, error } = buildBeyParts(row, catalog, 1, t);
    if (error || !parts) {
      setErr(error ?? t("Pick the bey's parts from the suggestions."));
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await adminRecordBey(token, regId, parts);
      setRow(emptySlot());
      await onDone();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Record failed"));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="form" style={{ marginTop: 8 }}>
      <p className="card-title">{t("Record a bey's parts myself")}</p>
      <BeyFields row={row} catalog={catalog} onEdit={edit} taken={taken} />
      {err && <p className="alert alert--err">{err}</p>}
      <button className="btn btn--primary" type="submit" disabled={busy || !catalog || blank}>
        {busy ? t("Saving…") : t("Record bey parts (this device)")}
      </button>
    </form>
  );
}

// Admin captures the whole deck photo on their own device (R5.2, D18).
function AdminDeckPhotoForm({
  token,
  regId,
  onDone,
}: {
  token: string;
  regId: string;
  onDone: () => Promise<void>;
}) {
  const { t } = useT();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function capture(f: File | null) {
    if (!f) return;
    setBusy(true);
    setErr("");
    try {
      await adminDeckPhoto(token, regId, f);
      await onDone();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : t("Capture failed"));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="form" style={{ marginTop: 8 }}>
      <p className="card-title">{t("No deck photo yet")}</p>
      <p className="muted">{t("Capture the whole deck on this device, or ask the participant to upload one.")}</p>
      <label className="filebtn">
        {busy ? t("Uploading…") : t("📷 Take / choose deck photo (this device)")}
        <input
          type="file"
          accept="image/*"
          capture="environment"
          style={{ display: "none" }}
          onChange={(e) => capture(e.target.files?.[0] ?? null)}
        />
      </label>
      {err && <p className="alert alert--err">{err}</p>}
    </div>
  );
}

