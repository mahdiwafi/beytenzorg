"use client";

// /events — every open or closed event to join, across seasons (R2.3/D81).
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
  FamilyView,
  family,
  listEvents,
  myRegistrations,
  registerForEvent,
  RegistrationView,
} from "@/lib/api";
import { useT } from "@/lib/i18n";
import { failureMessage } from "@/lib/failure";
import { signOut, useRequireAuth } from "@/lib/session";

export default function EventsPage() {
  const { token, account } = useRequireAuth();
  const { t } = useT();
  const [events, setEvents] = useState<EventView[]>([]);
  const [mine, setMine] = useState<RegistrationView[]>([]);
  const [fam, setFam] = useState<FamilyView | null>(null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  // A registration message is good news; a failed load or registration is not.
  // They shared one string before, so errors rendered in the success colour.
  const [noticeOK, setNoticeOK] = useState(true);

  useEffect(() => {
    if (!token) return;
    let alive = true;
    async function load() {
      try {
        const [pub, regs, familyRes] = await Promise.all([
          listEvents(),
          myRegistrations(token!),
          family(token!),
        ]);
        if (!alive) return;
        setEvents(pub.events);
        setMine(regs.registrations);
        setFam(familyRes.family);
      } catch (err) {
        if (!alive) return;
        // A rejected token is not a message to read: drop it and let the guard
        // send the visitor to /login with this page as the way back.
        if (err instanceof ApiAuthError) signOut();
        else {
          setNoticeOK(false);
          setNotice(failureMessage(err, t, t("Could not load the events.")));
        }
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
      setEvents(pub.events);
    } catch (err) {
      if (err instanceof ApiAuthError) signOut();
      else {
        setNoticeOK(false);
        setNotice(failureMessage(err, t, t("Could not load the events.")));
      }
    }
  }

  async function reloadMine() {
    if (!token) return;
    try {
      const regs = await myRegistrations(token);
      setMine(regs.registrations);
    } catch (err) {
      if (err instanceof ApiAuthError) signOut();
    }
  }

  async function doRegister(eventId: string) {
    if (!token) return;
    setBusy(true);
    setNotice("");
    try {
      const res = await registerForEvent(token, eventId);
      setNoticeOK(true);
      setNotice(res.message);
      await refresh();
      await reloadMine();
    } catch (err) {
      setNoticeOK(false);
      setNotice(failureMessage(err, t, t("Registration failed")));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          {notice && <p className={noticeOK ? "alert alert--ok" : "alert alert--err"}>{notice}</p>}
          {token && account ? (
            <EventsPanel
              events={events}
              mine={mine}
              busy={busy}
              token={token}
              username={account.username}
              family={fam}
              onRegister={doRegister}
              onFamilyRegistered={() => {
                void reloadMine();
              }}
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
