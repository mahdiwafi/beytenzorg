"use client";

// The desk page (D48, R5.5). A participant's QR opens /scan?code=… so the admin
// lands on that registration and nothing else: no tabs, no season/event admin
// panel above it, and on a phone the registration itself is rendered before the
// queue. Before this, a scan opened the full app with the review panel far down
// the admin tab, so the admin had to scroll to see who was in front of them.

import { useEffect, useState } from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { adminRegistrationByProof, AdminRegDetail, ApiAuthError } from "@/lib/api";
import {
  readStoredToken,
  scanCodeFromURL,
  takeScanPrefetch,
  useBrowserValue,
  useHydrated,
  withScanTimeout,
} from "@/lib/scan";

// Split out like the home page does: the review panel carries the QR renderer,
// and the desk page only ever needs it once a code has resolved.
const AdminReview = dynamic(
  () => import("@/components/bey").then((m) => m.AdminReview),
  { ssr: false },
);

// Turn a failed desk lookup into something the admin can act on. The backend
// sends a bare message ("not found", "admin role required"); ApiAuthError is an
// expired session, and "timeout" comes from withScanTimeout.
function describeLookupError(err: unknown, code: string): string {
  if (err instanceof ApiAuthError) return "Your session has expired — sign in again and rescan.";
  const msg = err instanceof Error ? err.message : "";
  if (msg === "not found") return `No registration matches code ${code}.`;
  if (msg === "admin role required") return `Code ${code} is a desk scan — it needs an admin account to open.`;
  if (msg === "timeout") return "The desk lookup timed out — check the connection and scan again.";
  return "Could not open the scanned code.";
}

export default function ScanPage() {
  const router = useRouter();
  // Browser-only values, read through useSyncExternalStore so the hydration
  // render uses the server snapshot ("") and matches the server HTML.
  const code = useBrowserValue(scanCodeFromURL);
  const token = useBrowserValue(readStoredToken);

  // False in the server HTML (where the code and the token are both unknown) and
  // true once hydrated, so the first paint is a neutral shell rather than copy
  // that only fits one of the cases below.
  const hydrated = useHydrated();

  const [detail, setDetail] = useState<AdminRegDetail | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!code || !token || detail) return;
    let alive = true;
    // The layout's inline script may already have this in flight (it starts
    // while the HTML is parsing); use it if so.
    const lookup = takeScanPrefetch(code) ?? adminRegistrationByProof(token, code);
    withScanTimeout(lookup)
      .then((res) => {
        if (alive) setDetail(res.registration);
      })
      .catch((err) => {
        if (alive) setError(describeLookupError(err, code));
      });
    return () => {
      alive = false;
    };
  }, [code, token, detail]);

  if (!hydrated) {
    return (
      <main className="app app--desk">
        <p className="alert alert--info">Opening the scanned registration…</p>
      </main>
    );
  }

  // No code at all: someone opened /scan by hand.
  if (!code) {
    return (
      <main className="auth-wrap">
        <section className="auth-card rise">
          <h1 className="h2">Desk scan</h1>
          <p className="muted">
            This page opens a participant&apos;s registration from the QR they show at the desk.
            Scan the QR with your camera, or type the code on the admin page.
          </p>
          <Link className="btn btn--primary btn--block" href="/">
            Open Beytenzorg
          </Link>
        </section>
      </main>
    );
  }

  // Signed out. Carry the code through /login as the way back, so the admin
  // signs in and the registration opens without a second scan (D48).
  if (!token) {
    return (
      <main className="auth-wrap">
        <section className="auth-card rise">
          <h1 className="h2">Scanned {code}</h1>
          <p className="muted">Sign in as an admin and this registration opens straight away.</p>
          <Link
            className="btn btn--primary btn--block"
            href={`/login?next=${encodeURIComponent(`/scan?code=${code}`)}`}
          >
            Sign in to open it
          </Link>
        </section>
      </main>
    );
  }

  if (error) {
    return (
      <main className="app app--desk">
        <p className="alert alert--err">{error}</p>
        <Link className="btn btn--ghost" href="/">
          Open Beytenzorg
        </Link>
      </main>
    );
  }

  if (!detail) {
    return (
      <main className="app app--desk">
        <p className="alert alert--info">Opening scanned registration {code}…</p>
      </main>
    );
  }

  return (
    <main className="app app--desk">
      <AdminReview
        token={token}
        eventId={detail.event_id}
        initialRegistrationId={detail.id}
        initialDetail={detail}
        closeLabel="← Back to the app"
        onClose={() => router.push("/")}
      />
    </main>
  );
}
