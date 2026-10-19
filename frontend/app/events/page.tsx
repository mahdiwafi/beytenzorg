"use client";

// /events — the season as a list of events to join (R2.3).
//
// Signed-in only (D63): the board is the one public page, and the door for
// someone without an account is an event's join link (R2.4), which leads here
// through /login. This page also fetches your own registrations, because that
// is what turns a card's button into "you are registered".

import { useEffect, useState } from "react";
import { Navbar } from "@/components/navbar";
import { EventsPanel } from "@/components/events";
import {
  ApiAuthError,
  EventView,
  listEvents,
  myRegistrations,
  registerForEvent,
  RegistrationView,
  Season,
} from "@/lib/api";
import { useT } from "@/lib/i18n";
import { signOut, useRequireAuth } from "@/lib/session";

export default function EventsPage() {
  const { token, account } = useRequireAuth();
  const { t } = useT();
  const [season, setSeason] = useState<Season | null>(null);
  const [events, setEvents] = useState<EventView[]>([]);
  const [mine, setMine] = useState<RegistrationView[]>([]);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");

  useEffect(() => {
    if (!token) return;
    let alive = true;
    async function load() {
      try {
        const pub = await listEvents();
        const regs = await myRegistrations(token!);
        if (!alive) return;
        setSeason(pub.season);
        setEvents(pub.events);
        setMine(regs.registrations);
      } catch (err) {
        if (!alive) return;
        // A rejected token is not a message to read: drop it and let the guard
        // send the visitor to /login with this page as the way back.
        if (err instanceof ApiAuthError) signOut();
        else setNotice(err instanceof Error ? err.message : t("Could not load the events."));
      }
    }
    load();
    return () => {
      alive = false;
    };
  }, [token, t]);

  async function refresh() {
    if (!token) return;
    try {
      const pub = await listEvents();
      setSeason(pub.season);
      setEvents(pub.events);
    } catch (err) {
      if (err instanceof ApiAuthError) signOut();
      else setNotice(err instanceof Error ? err.message : t("Could not load the events."));
    }
  }

  async function doRegister(eventId: string) {
    if (!token) return;
    setBusy(true);
    setNotice("");
    try {
      const res = await registerForEvent(token, eventId);
      setNotice(res.message);
      await refresh();
      const regs = await myRegistrations(token);
      setMine(regs.registrations);
    } catch (err) {
      setNotice(err instanceof Error ? err.message : t("Registration failed"));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          {notice && <p className="alert alert--ok">{notice}</p>}
          {token && account ? (
            <EventsPanel
              season={season}
              events={events}
              mine={mine}
              busy={busy}
              token={token}
              username={account.username}
              onRegister={doRegister}
              onRefresh={refresh}
            />
          ) : (
            <p className="faint">{t("Signing you in…")}</p>
          )}
        </div>
      </main>
    </>
  );
}
