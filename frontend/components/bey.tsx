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
  deleteBey,
  gFormat,
  listCatalog,
  myBeys,
  PartType,
  RegistrationView,
  submitBey,
  uploadDeckPhoto,
} from "@/lib/api";

export const REG_STATUS_LABEL: Record<string, string> = {
  registered: "Registered",
  submitted: "Deck submitted",
  confirmed: "Confirmed",
  added_to_bracket: "In bracket",
  cancelled: "Cancelled",
};

const REG_STATUS_COLOR: Record<string, string> = {
  registered: "#6b7060",
  submitted: "#ffb020",
  confirmed: "#8ac541",
  added_to_bracket: "#bdd631",
  cancelled: "#ff4d5e",
};

function editable(s: string) {
  return s === "registered" || s === "submitted";
}

export function StatusPill({ status }: { status: string }) {
  return (
    <span className="status" style={dot(REG_STATUS_COLOR[status] ?? "#6b7060")}>
      {REG_STATUS_LABEL[status] ?? status}
    </span>
  );
}

// Status-pill colour arrives as the `--dot` custom property.
function dot(color: string): React.CSSProperties {
  return { "--dot": color } as React.CSSProperties;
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
    // means depends on the blade's line (D49), so the shape is worked out first.
    const ready: BeyParts[] = [];
    for (let i = 0; i < rows.length; i++) {
      const s = rows[i];
      const n = count + i + 1;
      const { blade, cx, ratchetIntegrated, expand } = shapeOf(s, catalog);
      const any = [s.blade, s.chip, s.over, s.assist, s.ratchet, s.bit].some((v) => v.trim() !== "");
      if (!any) continue;
      // Which parts this row must have, once the blade's line is known (D49).
      const required: (keyof Slot)[] = blade
        ? [
            "blade",
            "bit",
            ...(cx ? (["chip", "assist"] as (keyof Slot)[]) : []),
            ...(ratchetIntegrated ? [] : (["ratchet"] as (keyof Slot)[])),
          ]
        : ["blade", "bit", "ratchet"];
      if (required.some((k) => s[k].trim() === "")) {
        setErr(`Bey ${n} is half filled in — pick every part for it, or clear the row.`);
        return;
      }
      if (!blade) {
        setErr(`Bey ${n}: "${s.blade.trim()}" is not in the blade list — pick one from the suggestions.`);
        return;
      }
      const bit = resolvePart(catalog, ["bit"], s.bit);
      if (!bit) {
        setErr(`Bey ${n}: "${s.bit.trim()}" is not in the bit list — pick one from the suggestions.`);
        return;
      }
      const parts: BeyParts = { blade_id: blade.id, bit_id: bit.id };
      if (cx) {
        const chip = resolvePart(catalog, ["chip"], s.chip);
        const assist = resolvePart(catalog, ["assist_blade"], s.assist);
        if (!chip) {
          setErr(`Bey ${n}: "${s.chip.trim()}" is not in the chip list — pick one from the suggestions.`);
          return;
        }
        if (!assist) {
          setErr(`Bey ${n}: "${s.assist.trim()}" is not in the assist blade list — pick one from the suggestions.`);
          return;
        }
        parts.chip_id = chip.id;
        parts.assist_blade_id = assist.id;
        // An Over Blade only fits an Expand blade. The field is disabled
        // otherwise, so anything typed there is stale and stays unsent; when the
        // blade IS an Expand one, a filled field has to be a real part.
        if (expand && s.over.trim()) {
          const over = resolvePart(catalog, ["over_blade"], s.over);
          if (!over) {
            setErr(`Bey ${n}: "${s.over.trim()}" is not in the over blade list — pick one from the suggestions.`);
            return;
          }
          parts.over_blade_id = over.id;
        }
      }
      if (!ratchetIntegrated) {
        const ratchet = resolvePart(catalog, ["ratchet"], s.ratchet);
        if (!ratchet) {
          setErr(`Bey ${n}: "${s.ratchet.trim()}" is not in the ratchet list — pick one from the suggestions.`);
          return;
        }
        // ClockMirage takes only the taller "…5" ratchets (D49) — checked here
        // so the message is instant, and again on the server.
        if (blade.name === "ClockMirage" && !ratchet.name.endsWith("5")) {
          setErr(`Bey ${n}: ClockMirage only takes the "…5" ratchets (like 3-85 or 9-65), not ${ratchet.name}.`);
          return;
        }
        parts.ratchet_id = ratchet.id;
      }
      ready.push(parts);
    }
    if (ready.length === 0) {
      setErr("Fill in at least one bey before submitting.");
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
      setErr(ex instanceof Error ? ex.message : "Submit failed");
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
      setErr(ex instanceof Error ? ex.message : "Deck photo failed");
    } finally {
      setBusy(false);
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
      setErr(ex instanceof Error ? ex.message : "Remove failed");
    } finally {
      setBusy(false);
    }
  }

  const byType = (...types: PartType[]) => (catalog ?? []).filter((p) => types.includes(p.type));
  const deckReady = deckFull && hasDeckPhoto;
  // Short guidance when the deck is not ready yet.
  const left = Math.max(0, deck - count);
  let hint = "";
  if (canEdit && beys !== null && !deckReady) {
    if (count >= deck) {
      hint = "Deck parts full — add ONE photo of your whole deck to finish.";
    } else if (!hasDeckPhoto) {
      hint = `${count}/${deck} beys declared — fill the rest below, then add one photo of your whole deck.`;
    } else {
      hint = `${count}/${deck} beys declared — ${left === 1 ? "declare your last bey" : `declare the other ${left} beys`} below.`;
    }
  }

  const setSlot = (i: number, key: keyof Slot, v: string) =>
    setSlots((prev) => ({ ...prev, [i]: { ...(prev[i] ?? emptySlot()), [key]: v } }));
  // A row counts as ready when it has every part its blade asks for (D49) — but
  // before a blade is picked, "ready" stays the basic Blade + Ratchet + Bit.
  const filledRows = rows.filter((s) => {
    const { blade, cx, ratchetIntegrated } = shapeOf(s, catalog);
    const required: (keyof Slot)[] = blade
      ? [
          "blade",
          "bit",
          ...(cx ? (["chip", "assist"] as (keyof Slot)[]) : []),
          ...(ratchetIntegrated ? [] : (["ratchet"] as (keyof Slot)[])),
        ]
      : ["blade", "bit", "ratchet"];
    return required.every((k) => s[k].trim() !== "");
  }).length;

  return (
    <article className="card card--hover rise" style={style}>
      <div className="between">
        <div>
          <h3 className="card-title">{reg.event.name}</h3>
          <p className="muted">{new Date(reg.event.date).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</p>
        </div>
        <StatusPill status={reg.status} />
      </div>

      <p className="muted">
        Format: <strong>{gFormat(deck)}</strong>
        {beys !== null && (
          <>
            {" "}· {count}/{deck} {deck === 1 ? "bey" : "beys"} declared
            {" · "}deck photo {hasDeckPhoto ? "✓" : "missing"}
          </>
        )}
      </p>

      {/* What is still missing, while the deck can change (R4). */}
      {canEdit && beys !== null && !deckReady && (
        <p className="muted">
          {count === 0 && !hasDeckPhoto ? (
            <>
              Declare your bey parts below, then take <strong>one photo of your whole deck</strong>{" "}
              {deck === 1 ? "(your single bey)" : `(all ${deck} beys laid out together)`} so the admin can check it at the desk.
            </>
          ) : (
            hint
          )}
        </p>
      )}

      {reg.proof_code ? (
        <div className="proof">
          {/* The desk QR is here from <em>deck submission</em>, not from
              acceptance (D47): the admin scans it to pull up this exact
              registration and run the deck check and the payment, so waiting for
              the confirm would leave them nothing to scan. Encoded as a link so
              the phone's own camera app reads it — no scanner, no permission. */}
          <div className="kicker">Your desk QR</div>
          <div className="proof-code">{reg.proof_code}</div>
          {origin && (
            <div className="qr-wrap">
              <div className="qr-box">
                <QRCodeSVG value={`${origin}/scan?code=${reg.proof_code}`} size={128} level="M" />
              </div>
              <p className="muted">
                {canEdit && !deckReady
                  ? "Finish your deck above, then show this at the desk — the admin scans it and your deck photo and payment come up for checking."
                  : "Show this at the desk — the admin scans it and your deck photo and payment come up for checking, with no queue searching."}
              </p>
            </div>
          )}
        </div>
      ) : reg.status === "cancelled" ? (
        <p className="muted">This registration was cancelled.</p>
      ) : canEdit ? (
        <p className="muted">Your desk QR appears here as soon as your deck is submitted.</p>
      ) : (
        <p className="muted">Your desk QR appears once the admin confirms your payment &amp; deck.</p>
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
              {b.source === "admin" && <div className="part-sub" style={{ marginTop: 4 }}>recorded by admin</div>}
              <button className="btn btn--danger btn--sm" style={{ marginTop: 6 }}
                onClick={() => remove(b.id)} disabled={busy}>
                Remove bey {i + 1}
              </button>
            </div>
          ))}
        </div>
      )}

      {canEdit && hasDeckPhoto && (
        <div>
          <PhotoImg src={deckPhotoUrl} token={token} alt={`Your ${gFormat(deck)} deck`} />
        </div>
      )}
      {canEdit && (
        <label className="filebtn">
          {hasDeckPhoto
            ? "📷 Replace deck photo"
            : "📷 Upload photo of your whole deck (all beys together)"}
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
            const { cx, ratchetIntegrated, expand } = shapeOf(s, catalog);
            return (
              <div key={i} className="bey-slot">
                <div className="kicker">
                  Bey {count + i + 1}
                  <span className="bey-slot-note">
                    {cx
                      ? expand
                        ? " · CX Expand (takes an Over Blade)"
                        : " · CX"
                      : ratchetIntegrated
                        ? " · no ratchet needed"
                        : ""}
                  </span>
                </div>
                <div className="row">
                  <PartPicker
                    label="Blade / main blade"
                    value={s.blade}
                    parts={byType(...BLADE_TYPES)}
                    onChange={(v) => setSlot(i, "blade", v)}
                    placeholder="Search, e.g. DranSword or Blitz"
                  />
                  {cx && (
                    <>
                      <PartPicker
                        label="Chip"
                        value={s.chip}
                        parts={byType("chip")}
                        onChange={(v) => setSlot(i, "chip", v)}
                      />
                      {/* An Over Blade only fits a CX Expand (Metal) main blade,
                          so a plain CX blade locks this slot (D49). */}
                      <PartPicker
                        label="Over blade"
                        value={s.over}
                        parts={byType("over_blade")}
                        onChange={(v) => setSlot(i, "over", v)}
                        disabled={!expand}
                        placeholder={expand ? "Search (optional)" : "Expand blades only"}
                      />
                      <PartPicker
                        label="Assist blade"
                        value={s.assist}
                        parts={byType("assist_blade")}
                        onChange={(v) => setSlot(i, "assist", v)}
                      />
                    </>
                  )}
                  {!ratchetIntegrated && (
                    <PartPicker
                      label={s.blade.trim().toLowerCase() === "clockmirage" ? "Ratchet (…5 only)" : "Ratchet"}
                      value={s.ratchet}
                      parts={byType("ratchet")}
                      onChange={(v) => setSlot(i, "ratchet", v)}
                    />
                  )}
                  <PartPicker
                    label="Bit"
                    value={s.bit}
                    parts={byType("bit")}
                    onChange={(v) => setSlot(i, "bit", v)}
                  />
                </div>
              </div>
            );
          })}
          <button className="btn btn--primary" type="submit" disabled={busy || !catalog || filledRows === 0}>
            {busy
              ? "Working…"
              : filledRows > 0
                ? `Add ${filledRows} ${filledRows === 1 ? "bey" : "beys"}${count === 0 ? " & submit deck" : ""}`
                : count === 0
                  ? `Declare ${deck === 1 ? "your bey" : `all ${deck} beys`}`
                  : "Add the next bey"}
          </button>
        </form>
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
const BLADE_TYPES: PartType[] = ["blade", "main_blade", "metal_blade", "ratchet_blade"];
const BLADE_SUFFIX: Partial<Record<PartType, string>> = {
  main_blade: " · CX",
  metal_blade: " · CX Expand",
  ratchet_blade: " · no ratchet",
};
const partLabel = (p: CatalogPart) => p.name + (BLADE_SUFFIX[p.type] ?? "");
const isCXBlade = (t: PartType) => t === "main_blade" || t === "metal_blade";

// What the blade typed so far makes of this row. An unrecognised or empty blade
// falls back to the basic shape, so the required fields stay stable while the
// user is still typing.
function shapeOf(row: Slot, catalog: CatalogPart[] | null) {
  const blade = resolvePart(catalog ?? [], BLADE_TYPES, row.blade);
  const cx = blade ? isCXBlade(blade.type) : false;
  return {
    blade,
    cx,
    // A ratchet-integrated blade brings its own; an Over Blade only fits the
    // Expand (Metal) main blades — the other CX blades lock that slot.
    ratchetIntegrated: blade?.type === "ratchet_blade",
    expand: blade?.type === "metal_blade",
  };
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
        placeholder={placeholder ?? "Search…"}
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

/* ------------------------------------------------------------------ */
/* Admin: per-event review queue (R5)                                  */
/* ------------------------------------------------------------------ */

export function AdminReview({
  token,
  eventId,
  initialRegistrationId,
  initialDetail,
  closeLabel = "Close review",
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
  const [queue, setQueue] = useState<AdminQueue | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(
    initialDetail?.id ?? initialRegistrationId ?? null,
  );
  const [detail, setDetail] = useState<AdminRegDetail | null>(initialDetail ?? null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [note, setNote] = useState("");

  async function refreshQueue() {
    try {
      const q = await adminQueue(token, eventId);
      setQueue(q);
      setNotice("");
      setSelectedId((prev) => (prev && q.registrations.some((r) => r.id === prev) ? prev : null));
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : "Failed to load queue");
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
      setNotice(ex instanceof Error ? ex.message : "Failed to load registration");
    }
  }

  async function refreshDetailAndQueue() {
    if (selectedId) {
      const res = await adminRegistration(token, selectedId);
      setDetail(res.registration);
    }
    await refreshQueue();
  }

  async function confirm() {
    if (!selectedId) return;
    setBusy(true);
    setNotice("");
    try {
      await adminConfirm(token, selectedId);
      setNotice("Confirmed ✓ (payment paid + deck verified; deck photo forwarded to WhatsApp record).");
      await refreshDetailAndQueue();
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : "Confirm failed");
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
      setNotice("Retake requested — participant was asked to re-upload the deck photo.");
      await refreshDetailAndQueue();
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : "Retake failed");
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
      setNotice(ex instanceof Error ? ex.message : "Add to bracket failed");
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    let alive = true;
    adminQueue(token, eventId)
      .then((q) => {
        if (!alive) return;
        setQueue(q);
        setNotice("");
        // A scanned QR (R5.5) says exactly who the admin is standing in front
        // of, so open that registration instead of making them hunt the queue.
        const focus = q.registrations.some((r) => r.id === initialRegistrationId)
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
        if (alive) setNotice(ex instanceof Error ? ex.message : "Failed to load queue");
      });
    return () => {
      alive = false;
    };
  }, [eventId, token, initialRegistrationId, initialDetail]);

  const ev = queue?.event;
  const rows = queue?.registrations ?? [];
  const deck = Math.max(1, ev?.deck_size ?? 1);

  return (
    <section className="panel rise" style={{ marginTop: 14 }}>
      <div className="between">
        <h2 className="h3">
          Review registrations{ev ? ` · ${ev.name}` : ""}
          {ev ? <span className="muted" style={{ fontWeight: 400 }}> ({gFormat(ev.deck_size)})</span> : null}
        </h2>
        <button className="btn btn--ghost btn--sm" onClick={() => { onClose(); }}>
          {closeLabel}
        </button>
      </div>
      <button className="btn btn--ghost btn--sm" style={{ marginTop: 8 }} onClick={refreshQueue}>Refresh queue</button>
      {notice && <p className="alert alert--ok" style={{ marginTop: 10 }}>{notice}</p>}
      {queue && rows.length === 0 && <p className="muted" style={{ marginTop: 10 }}>No registrations yet.</p>}

      <div className="review-grid">
        <div>
          <h3 className="card-title" style={{ marginBottom: 8 }}>Participants</h3>
          {rows.map((r) => (
            <button
              key={r.id}
              onClick={() => open(r.id)}
              className={`queue-item${selectedId === r.id ? " is-active" : ""}`}
            >
              <div style={{ textAlign: "left", flex: 1, minWidth: 0 }}>
                <div style={{ fontWeight: 700 }}>{r.username}</div>
                <div className="muted">{r.email}</div>
              </div>
              <StatusPill status={r.status} />
              <span className="muted" style={{ whiteSpace: "nowrap" }}>
                {r.has_photo ? `📷 ${r.bey_count}/${deck}` : `no photo · ${r.bey_count}/${deck}`}
              </span>
            </button>
          ))}
        </div>

        {detail && (
          <div className="card review-detail">
            <div className="between">
              <div>
                <h3 className="h3" style={{ margin: 0 }}>{detail.username}</h3>
                <p className="muted">{detail.email}</p>
              </div>
              <StatusPill status={detail.status} />
            </div>
            <p className="muted">
              Proof code: <strong className="tnum" style={{ letterSpacing: 1 }}>{detail.proof_code}</strong>
            </p>
            <p className="muted">
              Format: <strong>{gFormat(deck)}</strong> · {detail.beys.length}/{deck} beys declared · deck photo{" "}
              {detail.has_deck_photo ? "✓" : "missing"}
            </p>
            {detail.admin_note && (
              <p className="alert alert--err">
                Admin note: {detail.admin_note}
              </p>
            )}

            {/* The single deck photo (D18). */}
            {detail.has_deck_photo ? (
              <div style={{ margin: "8px 0" }}>
                <PhotoImg src={detail.deck_photo_url} token={token} alt={`Deck of ${detail.username}`} />
              </div>
            ) : (
              editable(detail.status) && (
                <AdminDeckPhotoForm token={token} regId={detail.id} onDone={refreshDetailAndQueue} />
              )
            )}

            {/* Declared bey parts */}
            {detail.beys.length === 0 ? (
              <p className="muted">No bey parts declared yet.</p>
            ) : (
              <div className="part-grid" style={{ margin: "8px 0" }}>
                {detail.beys.map((b, i) => (
                  <div key={b.id} className="part-box">
                    <div className="part-name">
                      Bey {i + 1} <span className="part-sub">{b.source === "admin" ? "· by admin" : "· by player"}</span>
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
                  <AdminAddBeyForm token={token} regId={detail.id} onDone={refreshDetailAndQueue} />
                )}
                {detail.beys.length < deck && detail.beys.length > 0 && (
                  <p className="alert alert--err">
                    {gFormat(deck)} event — needs {deck} declared beys before confirming, currently {detail.beys.length}.
                  </p>
                )}
                <div className="row" style={{ marginTop: 8 }}>
                  <input
                    className="input"
                    placeholder="Retake note (optional)"
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                  />
                  <button className="btn btn--ghost" onClick={retake} disabled={busy}>
                    Request retake
                  </button>
                  {/* The confirm button only appears once the deck is confirmable:
                      full bey deck AND the deck photo present (D17/D18). Before
                      that the steps above say exactly what is missing. */}
                  {detail.beys.length >= deck && detail.has_deck_photo && (
                    <button className="btn btn--primary" onClick={confirm} disabled={busy}>
                      ✓ Confirm — paid &amp; verified
                    </button>
                  )}
                </div>
              </>
            )}
            {detail.status === "confirmed" && (
              <div className="bracket-box">
                <p className="alert alert--ok" style={{ margin: 0 }}>Confirmed ✓ — payment marked paid and deck verified.</p>
                <button className="btn btn--primary" onClick={addToBracket} disabled={busy}>
                  {busy ? "Working…" : "＋ Add to Challonge bracket"}
                </button>
                {detail.event.challonge_url ? (
                  <p className="muted">
                    <a className="link" href={detail.event.challonge_url} target="_blank" rel="noreferrer">
                      Open the event&apos;s bracket ↗
                    </a>
                  </p>
                ) : (
                  <p className="muted">No bracket yet — a two-stage one (groups → double elim) is auto-created on Challonge the first time you add a player.</p>
                )}
              </div>
            )}
            {detail.status === "added_to_bracket" && (
              <div className="bracket-box">
                <p className="alert alert--ok" style={{ margin: 0 }}>✓ In the Challonge bracket (groups → double elim).</p>
                {detail.event.challonge_url && (
                  <p className="muted">
                    <a className="link" href={detail.event.challonge_url} target="_blank" rel="noreferrer">
                      Open the bracket ↗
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
}: {
  token: string;
  regId: string;
  onDone: () => Promise<void>;
}) {
  const [catalog, setCatalog] = useState<CatalogPart[] | null>(null);
  const [blade, setBlade] = useState("");
  const [ratchet, setRatchet] = useState("");
  const [bit, setBit] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    listCatalog()
      .then((res) => setCatalog(res.parts))
      .catch(() => undefined);
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!catalog) return;
    const b = resolvePart(catalog, BLADE_TYPES, blade);
    const r = resolvePart(catalog, ["ratchet"], ratchet);
    const t = resolvePart(catalog, ["bit"], bit);
    if (!b || !r || !t) {
      setErr("Pick a Blade, Ratchet and Bit from the suggestions.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await adminRecordBey(token, regId, { blade_id: b.id, ratchet_id: r.id, bit_id: t.id });
      setBlade("");
      setRatchet("");
      setBit("");
      await onDone();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Record failed");
    } finally {
      setBusy(false);
    }
  }

  const byType = (...types: PartType[]) => (catalog ?? []).filter((p) => types.includes(p.type));
  return (
    <form onSubmit={submit} className="form" style={{ marginTop: 8 }}>
      <p className="card-title">Record a bey&apos;s parts myself</p>
      <div className="row">
        <PartPicker label="Blade / main blade" value={blade} parts={byType(...BLADE_TYPES)} onChange={setBlade} />
        <PartPicker label="Ratchet" value={ratchet} parts={byType("ratchet")} onChange={setRatchet} />
        <PartPicker label="Bit" value={bit} parts={byType("bit")} onChange={setBit} />
      </div>
      {err && <p className="alert alert--err">{err}</p>}
      <button className="btn btn--primary" type="submit" disabled={busy || !catalog}>
        {busy ? "Saving…" : "Record bey parts (this device)"}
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
      setErr(ex instanceof Error ? ex.message : "Capture failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="form" style={{ marginTop: 8 }}>
      <p className="card-title">No deck photo yet</p>
      <p className="muted">Capture the whole deck on this device, or ask the participant to upload one.</p>
      <label className="filebtn">
        {busy ? "Uploading…" : "📷 Take / choose deck photo (this device)"}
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

