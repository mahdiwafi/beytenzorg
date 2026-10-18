"use client";

// The app's navigation (D63). Every page has a real URL now, so this is the one
// piece of chrome shared by all of them: it marks the section you are in, and it
// is honest about the wall — signed out it offers the board and the way in, and
// nothing that would land a visitor on a login page, because only the board
// and the how-to-play guide are public.
//
// It reads the session from the store, so signing in or out re-renders the bar
// without a reload.

import { useEffect, useRef } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { User } from "@/lib/api";
import { initials } from "@/lib/avatar";
import { signOut, useSession } from "@/lib/session";

// Every URL of the signed-in app is here, because every screen of it has a URL
// now: the three the old /me page held as tabs (events, my registrations,
// admin), your profile, and your account. `auth` means "only a signed-in
// visitor", `admin` means "only an admin" — a participant never sees a tab that
// would bounce them.
const TABS = [
  { href: "/", label: "Leaderboard", auth: false, admin: false },
  { href: "/how-to", label: "How to play", auth: false, admin: false },
  { href: "/me", label: "Me", auth: true, admin: false },
  { href: "/events", label: "Events", auth: true, admin: false },
  { href: "/me/registrations", label: "Registrations", auth: true, admin: false },
  { href: "/admin", label: "Admin", auth: true, admin: true },
  { href: "/account", label: "Account", auth: true, admin: false },
];

// A visitor sees the board and nothing that would bounce them at /login; a
// signed-in participant sees everything but Admin.
function visibleTabs(ready: boolean, account: User | null) {
  if (!ready || !account) return TABS.filter((t) => !t.auth);
  return TABS.filter((t) => !t.admin || account.role === "admin");
}

export function Navbar() {
  const { token, account, ready } = useSession();
  const pathname = usePathname();
  const router = useRouter();

  // The longest tab whose URL contains the current path wins, so
  // /me/registrations lights "Registrations" and not also "Me".
  const current = TABS.filter(
    (t) => pathname === t.href || (t.href !== "/" && pathname.startsWith(t.href + "/")),
  ).sort((a, b) => b.href.length - a.href.length)[0]?.href;

  // On a phone the tab strip scrolls horizontally, so the section you are in
  // can sit off-screen — and an active tab nobody can see is not navigation.
  // Bring it back into view whenever the section changes.
  const activeTab = useRef<HTMLAnchorElement | null>(null);
  useEffect(() => {
    activeTab.current?.scrollIntoView({ inline: "center", block: "nearest" });
  }, [current]);

  function logOut() {
    signOut();
    // Back to the public board: logging out must not leave the visitor staring
    // at a page they can no longer open.
    router.push("/");
  }

  return (
    <header className="nav">
      <div className="nav-inner">
        <Link className="brand" href="/" aria-label="Beytenzorg — leaderboard">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/btz-badge.png" alt="" width={32} height={32} />
          <span>Beytenzorg</span>
        </Link>

        <nav className="nav-tabs" aria-label="Sections">
          {visibleTabs(ready, account).map((t) => {
            const active = t.href === current;
            return (
              <Link
                key={t.href}
                ref={active ? activeTab : undefined}
                className={active ? "tab is-active" : "tab"}
                href={t.href}
                aria-current={active ? "page" : undefined}
              >
                {t.label}
              </Link>
            );
          })}
        </nav>

        {token && account ? (
          <div className="nav-users">
            <span className="nav-avatar" aria-hidden="true">
              {initials(account.username)}
            </span>
            <span className="faint" style={{ fontSize: 12 }}>
              {account.username}
            </span>
            <button className="linkbtn" onClick={logOut}>
              Log out
            </button>
          </div>
        ) : (
          <div className="nav-users">
            <Link className="linkbtn" href="/login">
              Log in
            </Link>
            <Link className="btn btn--primary btn--sm" href="/register">
              Create account
            </Link>
          </div>
        )}
      </div>
    </header>
  );
}
