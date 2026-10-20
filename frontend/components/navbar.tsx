"use client";

// The app's navigation (D63). Every page has a real URL now, so this is the one
// piece of chrome shared by all of them: it marks the section you are in, and it
// is honest about the wall — signed out it offers the board and the way in, and
// nothing that would land a visitor on a login page, because only the board
// and the how-to-play guide are public.
//
// It reads the session from the store, so signing in or out re-renders the bar
// without a reload.

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { User } from "@/lib/api";
import { initials } from "@/lib/avatar";
import { useT } from "@/lib/i18n";
import { signOut, useSession } from "@/lib/session";

// D78 — the bar carries the app's sections, and only those. The Leaderboard
// tab sits next to the brand that also goes to `/`; your profile is the name
// beside Log out (with account settings inside it); My history sits beside My
// registrations; and the guide is deliberately the last tab, at the far right.
// `auth` means "only a signed-in visitor", `admin` means "only an admin" — a
// participant never sees a tab that would bounce them.
//
// D79 — on a phone the secondary destinations (profile, account settings,
// registrations, history, admin, log out) move behind a burger at the far
// right. The tab strip still scrolls; the burger is the sub-navigation, not a
// second copy of the sections.
const TABS = [
  { href: "/", label: "Leaderboard", auth: false, admin: false },
  { href: "/events", label: "Events", auth: true, admin: false },
  { href: "/me/registrations", label: "My registrations", auth: true, admin: false },
  { href: "/me/matches", label: "My history", auth: true, admin: false },
  { href: "/admin", label: "Admin", auth: true, admin: true },
  { href: "/how-to", label: "How to play", auth: false, admin: false },
];

// A visitor sees the board and nothing that would bounce them at /login; a
// signed-in participant sees everything but Admin. Desk staff see the admin
// tab too — the page itself shows only their registration tools (D87).
function visibleTabs(ready: boolean, account: User | null) {
  if (!ready || !account) return TABS.filter((t) => !t.auth);
  return TABS.filter((t) => !t.admin || account.role === "admin" || account.role === "staff");
}

export function Navbar() {
  const { token, account, ready } = useSession();
  const { locale, setLocale, t } = useT();
  const pathname = usePathname();
  const router = useRouter();
  const [menuOpen, setMenuOpen] = useState(false);
  const burger = useRef<HTMLButtonElement | null>(null);
  const sheet = useRef<HTMLElement | null>(null);
  const wasOpen = useRef(false);

  // The longest tab whose URL contains the current path wins, so
  // /me/registrations lights "My registrations" and nothing else.
  const current = TABS.filter(
    (t) => pathname === t.href || (t.href !== "/" && pathname.startsWith(t.href + "/")),
  ).sort((a, b) => b.href.length - a.href.length)[0]?.href;

  // The name beside Log out is the profile link (D78), so it carries the
  // active state for the profile and account screens. My history has its own
  // tab, so it must not light the profile link too.
  const onProfile = pathname === "/me" || pathname === "/account";

  // On a phone the tab strip scrolls horizontally, so the section you are in
  // can sit off-screen — and an active tab nobody can see is not navigation.
  // Bring it back into view whenever the section changes.
  const activeTab = useRef<HTMLAnchorElement | null>(null);
  useEffect(() => {
    activeTab.current?.scrollIntoView({ inline: "center", block: "nearest" });
  }, [current]);

  // The burger sheet is a phone affordance: Escape closes it like any menu,
  // and the page behind it must not scroll away while it is open.
  useEffect(() => {
    if (!menuOpen) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") setMenuOpen(false);
    }
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    document.addEventListener("keydown", onKey);
    return () => {
      document.body.style.overflow = previous;
      document.removeEventListener("keydown", onKey);
    };
  }, [menuOpen]);

  // A menu that opens without moving focus leaves keyboard and screen-reader
  // users behind, so the first destination takes focus; closing hands it back
  // to the burger that opened it.
  useEffect(() => {
    if (menuOpen) {
      wasOpen.current = true;
      sheet.current?.querySelector<HTMLElement>("a, button")?.focus();
    } else if (wasOpen.current) {
      wasOpen.current = false;
      burger.current?.focus();
    }
  }, [menuOpen]);

  function logOut() {
    setMenuOpen(false);
    signOut();
    // Back to the public board: logging out must not leave the visitor staring
    // at a page they can no longer open.
    router.push("/");
  }

  return (
    <header className="nav">
      <div className="nav-inner">
        <Link
          className="brand"
          href="/"
          aria-label="Beytenzorg — leaderboard"
          onClick={() => setMenuOpen(false)}
        >
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/btz-badge.png" alt="" width={32} height={32} />
          <span>Beytenzorg</span>
        </Link>

        <nav className="nav-tabs" aria-label={t("Sections")}>
          {visibleTabs(ready, account).map((tab) => {
            const active = tab.href === current;
            return (
              <Link
                key={tab.href}
                ref={active ? activeTab : undefined}
                className={active ? "tab is-active" : "tab"}
                href={tab.href}
                aria-current={active ? "page" : undefined}
                onClick={() => setMenuOpen(false)}
              >
                {t(tab.label)}
              </Link>
            );
          })}
        </nav>

        {/* D80 — one tap swaps the whole UI between Indonesian and English.
            It sits outside the account cluster so a signed-out visitor (the
            public board) can reach it too. */}
        <button
          className="lang-switch"
          type="button"
          title={locale === "id" ? t("Switch to English") : t("Switch to Indonesian")}
          aria-label={locale === "id" ? t("Switch to English") : t("Switch to Indonesian")}
          onClick={() => setLocale(locale === "id" ? "en" : "id")}
        >
          {locale === "id" ? "ID" : "EN"}
        </button>

        {token && account ? (
          <div className="nav-users">
            <Link
              className={onProfile ? "nav-user is-active" : "nav-user"}
              href="/me"
              title={t("Your profile")}
              aria-label={`${account.username} — ${t("your profile")}`}
            >
              <span className="nav-avatar" aria-hidden="true">
                {initials(account.username)}
              </span>
              <span className="nav-user__name">{account.username}</span>
            </Link>
            <button className="linkbtn" onClick={logOut}>
              {t("Log out")}
            </button>
            <button
              ref={burger}
              className="nav-burger"
              type="button"
              aria-label={menuOpen ? t("Close menu") : t("Open menu")}
              aria-expanded={menuOpen}
              aria-controls={menuOpen ? "nav-menu" : undefined}
              onClick={() => setMenuOpen((open) => !open)}
            >
              <span />
              <span />
              <span />
            </button>
          </div>
        ) : (
          <div className="nav-users">
            <Link className="linkbtn" href="/login">
              {t("Sign in")}
            </Link>
            <Link className="btn btn--primary btn--sm" href="/register">
              {t("Create account")}
            </Link>
          </div>
        )}
      </div>

      {/* D79 — the phone sub-navigation. A scrim closes it on a tap anywhere
          outside the card, and every link closes it on the way out. It is
          portalled to <body> because the header's backdrop-filter would
          otherwise become the containing block for the fixed scrim and sheet. */}
      {menuOpen &&
        token &&
        account &&
        createPortal(
          <>
            <button
              className="nav-scrim"
              type="button"
              aria-label={t("Close menu")}
              onClick={() => setMenuOpen(false)}
            />
            <nav ref={sheet} className="nav-sheet" id="nav-menu" aria-label={t("Account")}>
              <Link className="nav-sheet__id" href="/me" onClick={() => setMenuOpen(false)}>
                <span className="nav-avatar" aria-hidden="true">
                  {initials(account.username)}
                </span>
                <span>
                  <b>{account.username}</b>
                  <small>{t("View profile")}</small>
                </span>
              </Link>
              <span className="nav-sheet__sep" aria-hidden="true" />
              <Link
                className={pathname === "/me/registrations" ? "is-active" : undefined}
                href="/me/registrations"
                onClick={() => setMenuOpen(false)}
              >
                {t("My registrations")}
              </Link>
              <Link
                className={pathname === "/me/matches" ? "is-active" : undefined}
                href="/me/matches"
                onClick={() => setMenuOpen(false)}
              >
                {t("My history")}
              </Link>
              <Link
                className={pathname === "/account" ? "is-active" : undefined}
                href="/account"
                onClick={() => setMenuOpen(false)}
              >
                {t("Account settings")}
              </Link>
              {(account.role === "admin" || account.role === "staff") && (
                <Link href="/admin" onClick={() => setMenuOpen(false)}>
                  {t("Admin")}
                </Link>
              )}
              <span className="nav-sheet__sep" aria-hidden="true" />
              <button className="nav-sheet__out" type="button" onClick={logOut}>
                {t("Log out")}
              </button>
            </nav>
          </>,
          document.body,
        )}
    </header>
  );
}
