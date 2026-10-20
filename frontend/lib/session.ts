"use client";

// The browser session: the JWT in localStorage plus the account behind it, held
// in one small store. The navbar, the board's own line and every signed-in page
// read the same object, so signing in or out updates all of them without a
// reload, and one `GET /api/auth/me` is shared instead of one per component.
//
// D63: the board is public and everything else needs an account, so this is
// also where "signed out" turns into a redirect (useRequireAuth below).

import { useEffect, useSyncExternalStore } from "react";
import { usePathname, useRouter } from "next/navigation";
import { me, User } from "@/lib/api";
import { useBrowserValue } from "@/lib/scan";

const TOKEN_KEY = "beytenzorg_token";

// `ready` is false until localStorage has been read. Pages that must not flash
// the wrong chrome wait for it; the server sends the signed-out snapshot, so the
// first client render matches what the server rendered (the same trick
// lib/scan.ts's useBrowserValue uses) and hydration stays clean.
type Session = { token: string; account: User | null; ready: boolean };

const SERVER: Session = { token: "", account: null, ready: false };

let snapshot: Session = SERVER;
let adopted = false;
const listeners = new Set<() => void>();

function emit(next: Session) {
  snapshot = next;
  for (const l of listeners) l();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

// Read the token that is already in localStorage, once per page load.
function adopt() {
  if (adopted || typeof window === "undefined") return;
  adopted = true;
  const token = localStorage.getItem(TOKEN_KEY) ?? "";
  if (!token) {
    emit({ token: "", account: null, ready: true });
    return;
  }
  emit({ token, account: null, ready: false });
  me(token).then(
    (account) => emit({ token, account, ready: true }),
    // An expired or revoked token is not an error the user can act on — drop it
    // and let the page fall back to its signed-out state.
    () => {
      localStorage.removeItem(TOKEN_KEY);
      emit({ token: "", account: null, ready: true });
    },
  );
}

export function useSession(): Session {
  const session = useSyncExternalStore(subscribe, () => snapshot, () => SERVER);
  useEffect(adopt, []);
  return session;
}

// Called by the sign-in / sign-up pages the moment the API answers.
export function setSession(token: string, account: User) {
  adopted = true;
  localStorage.setItem(TOKEN_KEY, token);
  emit({ token, account, ready: true });
}

export function signOut() {
  adopted = true;
  localStorage.removeItem(TOKEN_KEY);
  emit({ token: "", account: null, ready: true });
}

// A signed-in page's guard. Returns the session so the page can render with it;
// a visitor without one is sent to /login carrying the path they wanted.
export function useRequireAuth(): Session {
  const session = useSession();
  const router = useRouter();
  const pathname = usePathname();

  useEffect(() => {
    if (session.ready && !session.token) {
      router.replace(`/login?next=${encodeURIComponent(pathname)}`);
    }
  }, [session.ready, session.token, router, pathname]);

  return session;
}

// A query parameter, read the way a browser-only value has to be read: the
// server snapshot is "" so the first paint matches the server HTML, and the real
// value appears after hydration (lib/scan.ts's useBrowserValue).
export function useQueryParam(name: string): string {
  return useBrowserValue(() => new URLSearchParams(window.location.search).get(name) ?? "");
}

// `next` arrives in the URL, so it is attacker-shaped by default: only a path on
// this site may be a redirect target. `//evil.example` is a valid absolute URL
// to a browser, which is exactly the trick this blocks — and so is `/\evil.example`,
// because the URL parser treats a backslash as a slash for http(s), turning that
// into the same protocol-relative URL. Control characters are refused too, since
// browsers strip them and can then read a path as an authority.
export function safeNext(value: string | null | undefined, fallback = "/me"): string {
  if (!value) return fallback;
  if (!value.startsWith("/")) return fallback;
  if (value[1] === "/" || value[1] === "\\") return fallback;
  if (value.includes("\\")) return fallback;
  if (/[\u0000-\u001f]/.test(value)) return fallback;
  return value;
}
