"use client";

// Helpers for the desk QR (R5.5). The desk page (/scan, D48) is where a scan
// lands, and the board forwards the legacy `/?scan=` form to it; the rest is
// here because both need the same two browser-only reads (the code in the URL
// and the token in localStorage).

import { useSyncExternalStore } from "react";
import { AdminRegDetail } from "@/lib/api";

// How long the desk lookup waits before giving up. It is a couple of hundred ms
// when warm, so anything near this is a dead venue connection: better a clear
// message than an "Opening…" that never ends.
export const SCAN_TIMEOUT_MS = 25000;

// Read a browser-only value without breaking hydration: the server snapshot is
// always "", and React swaps in the real value after hydrating. The subscribe fn
// is a no-op — these values do not change during a session.
export function useBrowserValue(read: () => string): string {
  return useSyncExternalStore(
    () => () => {},
    read,
    () => "",
  );
}

// The code a QR carries. `code` is the current link (/scan?code=…), `scan` the
// legacy one (?scan=…). Browser-only, so read it through useBrowserValue.
export function scanCodeFromURL(param: "code" | "scan" = "code"): string {
  if (typeof window === "undefined") return "";
  return (new URLSearchParams(window.location.search).get(param) ?? "").trim().toUpperCase();
}

export function readStoredToken(): string {
  if (typeof window === "undefined") return "";
  return localStorage.getItem("beytenzorg_token") ?? "";
}

// The prefetch app/layout.tsx started while the HTML was parsing (see
// SCAN_PREFETCH there). Consumed once, and only for the code it was made for.
type ScanPrefetch = { code: string; promise: Promise<{ registration: AdminRegDetail }> };

export function takeScanPrefetch(code: string): Promise<{ registration: AdminRegDetail }> | null {
  if (typeof window === "undefined") return null;
  const w = window as unknown as { __btzScan?: ScanPrefetch };
  if (w.__btzScan && w.__btzScan.code === code) {
    const promise = w.__btzScan.promise;
    w.__btzScan = undefined;
    return promise;
  }
  return null;
}

// Race a lookup against the deadline so a dead venue connection ends in a
// message instead of a spinner that never stops.
export function withScanTimeout<T>(p: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return Promise.race([
    p,
    new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new Error("timeout")), SCAN_TIMEOUT_MS);
    }),
  ]).finally(() => clearTimeout(timer));
}

// False in the server-rendered HTML, true after hydration. Lets a page whose
// whole content depends on browser-only values (the code in the URL, the token
// in localStorage) render a neutral shell first instead of flashing copy that
// only applies to one of the cases.
export function useHydrated(): boolean {
  return useSyncExternalStore(
    () => () => {},
    () => true,
    () => false,
  );
}
