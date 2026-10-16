"use client";

// The app's navigation (D63). Every page has a real URL now, so this is the one
// piece of chrome shared by all of them: it marks the section you are in, and it
// is honest about the wall — signed out it offers the board and the way in, and
// nothing that would land a visitor on a login page, because only the board is
// public.
//
// It reads the session from the store, so signing in or out re-renders the bar
// without a reload.

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { initials } from "@/lib/avatar";
import { signOut, useSession } from "@/lib/session";

// `auth: true` = only shown to a signed-in visitor.
//
// Events and Admin are absent on purpose: they are still the tabs inside
// /me/registrations, and a nav entry that 404s is worse than a shorter nav. They
// appear here as the panels move to their own URLs.
const TABS = [
  { href: "/", label: "Leaderboard", auth: false },
  { href: "/me", label: "Me", auth: true },
  { href: "/me/registrations", label: "Registrations", auth: true },
];

export function Navbar() {
  const { token, account, ready } = useSession();
  const pathname = usePathname();
  const router = useRouter();

  // The longest tab whose URL contains the current path wins, so
  // /me/registrations lights "Registrations" and not also "Me".
  const current = TABS.filter(
    (t) => pathname === t.href || (t.href !== "/" && pathname.startsWith(t.href + "/")),
  ).sort((a, b) => b.href.length - a.href.length)[0]?.href;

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
          {TABS.filter((t) => !t.auth || ready).map((t) => {
            const active = t.href === current;
            return (
              <Link
                key={t.href}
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
