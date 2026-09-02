"use client";

// Participant bey submission (R4) and the admin review queue (R5) live here so
// the dashboard stays readable. Every photo is authenticated: <img> cannot send
// the bearer token, so PhotoImg fetches the bytes and shows an object URL.

import { FormEvent, useEffect, useState } from "react";
import {
  adminConfirm,
  adminQueue,
  adminRegistration,
  adminRetake,
  AdminQueue,
  AdminRegDetail,
  adminCaptureBey,
  authedImage,
  BeyView,
  CatalogPart,
  deleteBey,
  gFormat,
  listCatalog,
  myBeys,
  RegistrationView,
  submitBey,
} from "@/lib/api";

export const REG_STATUS_LABEL: Record<string, string> = {
  registered: "Registered",
  submitted: "Photo submitted",
  confirmed: "Confirmed",
  added_to_bracket: "In bracket",
  cancelled: "Cancelled",
};

const REG_STATUS_COLOR: Record<string, string> = {
  registered: "#6b7280",
  submitted: "#d97706",
  confirmed: "#16a34a",
  added_to_bracket: "#2563eb",
  cancelled: "#dc2626",
};

function editable(s: string) {
  return s === "registered" || s === "submitted";
}

export function StatusPill({ status }: { status: string }) {
  return (
    <span
      style={{
        color: "#fff",
        fontSize: 11,
        padding: "2px 8px",
        borderRadius: 999,
        whiteSpace: "nowrap",
        background: REG_STATUS_COLOR[status] ?? "#6b7280",
      }}
    >
      {REG_STATUS_LABEL[status] ?? status}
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
    return <div style={{ width: "100%", maxWidth: 260, height: 160, background: "#eef2f7", borderRadius: radius }} />;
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
/* Participant: upload / manage their bey(s) for one registration      */
/* ------------------------------------------------------------------ */

export function ParticipantBeyCard({
  reg,
  token,
  onChanged,
}: {
  reg: RegistrationView;
  token: string;
  onChanged: () => Promise<void>;
}) {
  const canEdit = editable(reg.status);
  const deck = Math.max(1, reg.event.deck_size || 1); // event G format
  const [catalog, setCatalog] = useState<CatalogPart[] | null>(null);
  const [beys, setBeys] = useState<BeyView[] | null>(null);
  const [blade, setBlade] = useState("");
  const [ratchet, setRatchet] = useState("");
  const [bit, setBit] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const count = beys?.length ?? 0;
  const deckFull = beys !== null && count >= deck;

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
        if (alive) setBeys(res.beys);
      })
      .catch(() => setBeys([]));
    return () => {
      alive = false;
    };
  }, [canEdit, reg.id, token]);

  async function upload(e: FormEvent) {
    e.preventDefault();
    if (!blade || !ratchet || !bit || !file) {
      setErr("Pick a Blade, Ratchet and Bit, then choose a photo.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      const fd = new FormData();
      fd.append("blade_id", blade);
      fd.append("ratchet_id", ratchet);
      fd.append("bit_id", bit);
      fd.append("photo", file);
      await submitBey(token, reg.id, fd);
      setBlade("");
      setRatchet("");
      setBit("");
      setFile(null);
      const b = await myBeys(token, reg.id);
      setBeys(b.beys);
      await onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Upload failed");
    } finally {
      setBusy(false);
    }
  }

  async function remove(beyId: string) {
    setBusy(true);
    setErr("");
    try {
      await deleteBey(token, reg.id, beyId);
      const b = await myBeys(token, reg.id);
      setBeys(b.beys);
      await onChanged();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Remove failed");
    } finally {
      setBusy(false);
    }
  }

  const byType = (t: string) => (catalog ?? []).filter((p) => p.type === t);

  return (
    <article style={s.card}>
      <div style={s.rowBetween}>
        <div>
          <h3 style={{ ...s.cardTitle, margin: 0 }}>{reg.event.name}</h3>
          <p style={s.muted}>{new Date(reg.event.date).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</p>
        </div>
        <StatusPill status={reg.status} />
      </div>

      <p style={s.muted}>
        Format: <strong>{gFormat(deck)}</strong>
        {beys !== null && (
          <>
            {" "}· {count}/{deck} {deck === 1 ? "bey" : "beys"} uploaded
          </>
        )}
      </p>

      {reg.proof_code ? (
        <div style={s.proofBox}>
          <div style={s.muted}>Your proof code</div>
          <div style={s.proofCode}>{reg.proof_code}</div>
        </div>
      ) : canEdit && deckFull ? (
        <p style={s.notice}>
          {deck === 1
            ? "Bey submitted ✓ — the admin will verify it on site."
            : `Deck complete (${count}/${deck}) ✓ — the admin will verify your beys on site.`}
        </p>
      ) : canEdit ? (
        <p style={s.muted}>
          {deck === 1
            ? "Upload a clear photo of your bey (Blade + Ratchet + Bit) so the admin can verify it on site."
            : `Upload photos of your ${deck} beys — each bey is one Blade + Ratchet + Bit combination.`}
        </p>
      ) : (
        <p style={s.muted}>Proof code appears after the admin confirms your payment &amp; bey.</p>
      )}

      {beys && beys.length > 0 && (
        <div style={{ display: "flex", flexWrap: "wrap", gap: 10, marginTop: 4 }}>
          {beys.map((b, i) => (
            <div key={b.id} style={{ maxWidth: 120 }}>
              <PhotoImg src={b.photo_url} token={token} alt={`Your bey ${i + 1}`} />
              {deck > 1 && (
                <div style={{ ...s.muted, textAlign: "center", fontWeight: 600 }}>Bey {i + 1}</div>
              )}
              <button style={s.xBtn} onClick={() => remove(b.id)} disabled={busy}>
                Remove {b.source === "admin" ? "(admin)" : ""}
              </button>
            </div>
          ))}
        </div>
      )}

      {canEdit && !deckFull && (
        <form onSubmit={upload} style={s.form}>
          <div style={s.rowWrap}>
            <PartSelect label="Blade" value={blade} parts={byType("blade")} onChange={setBlade} />
            <PartSelect label="Ratchet" value={ratchet} parts={byType("ratchet")} onChange={setRatchet} />
            <PartSelect label="Bit" value={bit} parts={byType("bit")} onChange={setBit} />
          </div>
          <label style={s.fileBtn}>
            {file ? `📷 ${file.name}` : "📷 Choose bey photo"}
            <input
              type="file"
              accept="image/png,image/jpeg,image/gif,image/webp"
              style={{ display: "none" }}
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
            />
          </label>
          {err && <p style={s.error}>{err}</p>}
          <button style={s.primary} type="submit" disabled={busy || !catalog}>
            {busy
              ? "Uploading…"
              : reg.status === "registered" && count === 0
                ? "Upload & submit bey"
                : deck > 1
                  ? `Add bey ${count + 1} of ${deck}`
                  : "Add another bey"}
          </button>
        </form>
      )}
    </article>
  );
}

function PartSelect({
  label,
  value,
  parts,
  onChange,
}: {
  label: string;
  value: string;
  parts: CatalogPart[];
  onChange: (v: string) => void;
}) {
  return (
    <label style={s.label}>
      {label}
      <select style={s.input} value={value} onChange={(e) => onChange(e.target.value)} required>
        <option value="">Choose…</option>
        {parts.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
    </label>
  );
}

/* ------------------------------------------------------------------ */
/* Admin: per-event review queue (R5)                                  */
/* ------------------------------------------------------------------ */

export function AdminReview({
  token,
  eventId,
  onClose,
}: {
  token: string;
  eventId: string;
  onClose: () => void;
}) {
  const [queue, setQueue] = useState<AdminQueue | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [detail, setDetail] = useState<AdminRegDetail | null>(null);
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
      setNotice("Confirmed ✓ (payment paid + bey verified; photo forwarded to WhatsApp record).");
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
      setNotice("Retake requested — participant was asked to re-upload.");
      await refreshDetailAndQueue();
    } catch (ex) {
      setNotice(ex instanceof Error ? ex.message : "Retake failed");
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
        setSelectedId((prev) => (prev && q.registrations.some((r) => r.id === prev) ? prev : null));
      })
      .catch((ex) => {
        if (alive) setNotice(ex instanceof Error ? ex.message : "Failed to load queue");
      });
    return () => {
      alive = false;
    };
  }, [eventId, token]);

  const ev = queue?.event;
  const rows = queue?.registrations ?? [];
  const deck = Math.max(1, ev?.deck_size ?? 1);

  return (
    <section style={{ border: "1px solid #e5e7eb", borderRadius: 12, padding: 14, marginTop: 14 }}>
      <div style={s.rowBetween}>
        <h2 style={{ ...s.cardTitle, fontSize: 18, margin: 0 }}>
          Review registrations{ev ? ` · ${ev.name}` : ""}
          {ev ? <span style={{ ...s.muted, fontWeight: 400 }}> ({gFormat(ev.deck_size)})</span> : null}
        </h2>
        <button style={s.ghost} onClick={() => { onClose(); }}>
          Close review
        </button>
      </div>
      <button style={s.ghost} onClick={refreshQueue}>Refresh queue</button>
      {notice && <p style={s.notice}>{notice}</p>}
      {queue && rows.length === 0 && <p style={s.muted}>No registrations yet.</p>}

      <div style={s.reviewLayout}>
        <div>
          <h3 style={s.cardTitle}>Participants</h3>
          {rows.map((r) => (
            <button
              key={r.id}
              onClick={() => open(r.id)}
              style={{
                ...s.rowCard,
                border: selectedId === r.id ? "2px solid #2563eb" : "1px solid #e5e7eb",
              }}
            >
              <div style={{ textAlign: "left", flex: 1, minWidth: 0 }}>
                <div style={{ fontWeight: 700 }}>{r.username}</div>
                <div style={s.muted}>{r.email}</div>
              </div>
              <StatusPill status={r.status} />
              <span style={s.muted}>
                {r.has_photo ? `📷 ${r.bey_count}/${deck}` : `no photo · 0/${deck}`}
              </span>
            </button>
          ))}
        </div>

        {detail && (
          <div style={s.detailCard}>
            <div style={s.rowBetween}>
              <div>
                <h3 style={{ margin: 0 }}>{detail.username}</h3>
                <p style={s.muted}>{detail.email}</p>
              </div>
              <StatusPill status={detail.status} />
            </div>
            <p style={s.muted}>
              Proof code: <strong style={{ letterSpacing: 1 }}>{detail.proof_code}</strong>
            </p>
            <p style={s.muted}>
              Format: <strong>{gFormat(deck)}</strong> · {detail.beys.length}/{deck} beys
            </p>
            {detail.admin_note && (
              <p style={{ ...s.error, background: "#fef2f2", padding: 6, borderRadius: 8 }}>
                Admin note: {detail.admin_note}
              </p>
            )}

            {detail.beys.length === 0 ? (
              <p style={s.empty}>No bey photo yet — the participant has not uploaded. Capture one below to confirm.</p>
            ) : (
              <div style={{ display: "flex", flexWrap: "wrap", gap: 12, margin: "8px 0" }}>
                {detail.beys.map((b) => (
                  <div key={b.id} style={{ flex: "1 1 200px", maxWidth: 280 }}>
                    <PhotoImg src={b.photo_url} token={token} alt={`${b.blade_name} ${b.ratchet_name}/${b.bit_name}`} />
                    <div style={{ fontSize: 13, marginTop: 4 }}>
                      <strong>{b.blade_name}</strong>
                      <div style={s.muted}>
                        {b.ratchet_name} / {b.bit_name} · {b.source === "admin" ? "admin photo" : "participant photo"}
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}

            {editable(detail.status) && (
              <>
                {detail.beys.length >= deck ? (
                  <p style={s.notice}>Deck complete ({deck}/{deck} beys) — nothing more to capture.</p>
                ) : (
                  <CaptureForm token={token} regId={detail.id} onDone={refreshDetailAndQueue} />
                )}
                {detail.beys.length < deck && detail.beys.length > 0 && (
                  <p style={s.error}>
                    {gFormat(deck)} event — needs {deck} beys before confirming, currently {detail.beys.length}.
                  </p>
                )}
                <div style={{ ...s.rowWrap, marginTop: 8 }}>
                  <input
                    style={s.input}
                    placeholder="Retake note (optional)"
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                  />
                  <button style={s.ghost} onClick={retake} disabled={busy}>
                    Request retake
                  </button>
                  <button
                    style={s.primary}
                    onClick={confirm}
                    disabled={busy || detail.beys.length < deck}
                  >
                    {detail.beys.length < deck
                      ? `Need ${deck - detail.beys.length} more bey${deck - detail.beys.length === 1 ? "" : "s"}`
                      : "✓ Confirm — paid & verified"}
                  </button>
                </div>
              </>
            )}
            {detail.status === "confirmed" && (
              <p style={s.notice}>Confirmed — ready to be added to the Challonge bracket (R6).</p>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

function CaptureForm({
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
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    listCatalog()
      .then((res) => setCatalog(res.parts))
      .catch(() => undefined);
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!blade || !ratchet || !bit || !file) {
      setErr("Pick parts and a photo taken from your device.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      const fd = new FormData();
      fd.append("blade_id", blade);
      fd.append("ratchet_id", ratchet);
      fd.append("bit_id", bit);
      fd.append("photo", file);
      await adminCaptureBey(token, regId, fd);
      setBlade(""); setRatchet(""); setBit(""); setFile(null);
      await onDone();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Capture failed");
    } finally {
      setBusy(false);
    }
  }

  const byType = (t: string) => (catalog ?? []).filter((p) => p.type === t);
  return (
    <form onSubmit={submit} style={{ ...s.form, marginTop: 8 }}>
      <p style={s.cardTitle}>Capture photo myself</p>
      <div style={s.rowWrap}>
        <PartSelect label="Blade" value={blade} parts={byType("blade")} onChange={setBlade} />
        <PartSelect label="Ratchet" value={ratchet} parts={byType("ratchet")} onChange={setRatchet} />
        <PartSelect label="Bit" value={bit} parts={byType("bit")} onChange={setBit} />
      </div>
      <label style={s.fileBtn}>
        {file ? `📷 ${file.name}` : "📷 Take / choose photo (this device)"}
        <input
          type="file"
          accept="image/*"
          capture="environment"
          style={{ display: "none" }}
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
      </label>
      {err && <p style={s.error}>{err}</p>}
      <button style={s.primary} type="submit" disabled={busy || !catalog}>
        {busy ? "Saving…" : "Attach photo & mark submitted"}
      </button>
    </form>
  );
}

/* ---------- local styles ---------- */

const s: Record<string, React.CSSProperties> = {
  card: {
    border: "1px solid #e5e7eb",
    borderRadius: 12,
    padding: 14,
    display: "flex",
    flexDirection: "column",
    gap: 8,
  },
  rowBetween: { display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8, flexWrap: "wrap" },
  rowWrap: { display: "flex", gap: 8, flexWrap: "wrap", alignItems: "flex-end" },
  cardTitle: { fontSize: 16, margin: 0 },
  muted: { color: "#6b7280", fontSize: 13, margin: "2px 0" },
  form: { display: "flex", flexDirection: "column", gap: 8 },
  label: { fontSize: 13, color: "#6b7280", display: "flex", flexDirection: "column", gap: 4, flex: 1, minWidth: 90 },
  input: {
    padding: 9,
    border: "1px solid #d1d5db",
    borderRadius: 8,
    fontSize: 14,
    background: "transparent",
    color: "inherit",
    width: "100%",
  },
  fileBtn: {
    border: "1px dashed #2563eb",
    borderRadius: 8,
    padding: 10,
    textAlign: "center",
    fontSize: 13,
    color: "#2563eb",
    cursor: "pointer",
    display: "block",
  },
  primary: {
    padding: 10,
    borderRadius: 8,
    border: 0,
    background: "#2563eb",
    color: "#fff",
    fontSize: 14,
    cursor: "pointer",
  },
  ghost: {
    padding: "6px 12px",
    borderRadius: 8,
    border: "1px solid #d1d5db",
    background: "transparent",
    color: "inherit",
    cursor: "pointer",
    fontSize: 13,
    marginRight: 6,
  },
  xBtn: {
    background: "none",
    border: "none",
    color: "#dc2626",
    cursor: "pointer",
    fontSize: 11,
    padding: "2px 0",
  },
  error: { color: "#dc2626", fontSize: 13, margin: 0 },
  notice: { color: "#16a34a", fontSize: 13, margin: "6px 0" },
  empty: { color: "#6b7280", fontSize: 14 },
  proofBox: {
    border: "1px dashed #16a34a",
    borderRadius: 10,
    padding: 10,
    textAlign: "center",
    marginTop: 4,
  },
  proofCode: { fontSize: 26, fontWeight: 800, letterSpacing: 2, color: "#16a34a" },
  reviewLayout: {
    display: "flex",
    flexDirection: "column",
    gap: 16,
    marginTop: 10,
  },
  rowCard: {
    display: "flex",
    alignItems: "center",
    gap: 8,
    width: "100%",
    padding: 10,
    borderRadius: 10,
    background: "transparent",
    color: "inherit",
    cursor: "pointer",
    fontSize: 14,
    marginBottom: 8,
    textAlign: "left",
  },
  detailCard: { border: "1px solid #e5e7eb", borderRadius: 12, padding: 14 },
};
