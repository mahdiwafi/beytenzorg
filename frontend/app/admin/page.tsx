"use client";

// /admin — the league's own tools (R1.6/R2/R5/R10): seasons, events, the two
// bracket→Rank-Points buttons, and the admin list.
//
// The role is checked here as well as by the API, which refuses every one of
// these calls to a participant (R1.5) — this is only so a participant who types
// the URL gets their own profile instead of a page of failed requests.

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { Navbar } from "@/components/navbar";
import { AdminPanel, AdminReviewModal } from "@/components/admin";
import { AdminFamilyPanel } from "@/components/family";
import { ApiAuthError, EventView, listAllEvents, listSeasons, Season, updateEvent } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { signOut, useRequireAuth } from "@/lib/session";

export default function AdminPage() {
  const { token, account, ready } = useRequireAuth();
  const { t } = useT();
  const router = useRouter();
  const [seasons, setSeasons] = useState<Season[]>([]);
  const [events, setEvents] = useState<EventView[]>([]);
  const [reviewEventId, setReviewEventId] = useState<string | null>(null);
  const [notice, setNotice] = useState("");

  const isAdmin = account?.role === "admin";
  // D87 — desk staff get the event list and the registration tools, not the
  // season/event/account administration.
  const canDesk = account?.role === "admin" || account?.role === "staff";

  // A participant who opens this URL is sent to their own profile once the
  // session is known — including the moment before the role arrives.
  useEffect(() => {
    if (ready && token && account && !canDesk) router.replace("/me");
  }, [ready, token, account, canDesk, router]);

  useEffect(() => {
    if (!token || !canDesk) return;
    let alive = true;
    async function load() {
      try {
        const [seasonsRes, eventsRes] = await Promise.all([listSeasons(token!), listAllEvents(token!)]);
        if (!alive) return;
        setSeasons(seasonsRes.seasons);
        setEvents(eventsRes.events);
      } catch (err) {
        if (!alive) return;
        if (err instanceof ApiAuthError) signOut();
        else setNotice(err instanceof Error ? err.message : t("Could not load the admin data."));
      }
    }
    load();
    return () => {
      alive = false;
    };
  }, [token, canDesk, t]);

  async function loadSeasons() {
    if (!token) return;
    try {
      const res = await listSeasons(token);
      setSeasons(res.seasons);
    } catch (err) {
      if (err instanceof ApiAuthError) signOut();
      else setNotice(err instanceof Error ? err.message : t("Could not load the seasons."));
    }
  }

  async function loadAdminEvents() {
    if (!token) return;
    try {
      const res = await listAllEvents(token);
      setEvents(res.events);
    } catch (err) {
      if (err instanceof ApiAuthError) signOut();
      else setNotice(err instanceof Error ? err.message : t("Could not load the events."));
    }
  }

  async function changeStatus(eventId: string, status: string) {
    if (!token) return;
    setNotice("");
    try {
      await updateEvent(token, eventId, { status: status as EventView["status"] });
      await loadAdminEvents();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : t("Update failed"));
    }
  }

  return (
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          {notice && <p className="alert alert--err">{notice}</p>}
          {token && account && canDesk ? (
            <>
              {isAdmin && <AdminFamilyPanel token={token} />}
              <AdminPanel
                token={token}
                seasons={seasons}
                events={events}
                username={account.username}
                isAdmin={isAdmin}
                onSeasonsChanged={() => {
                  loadSeasons();
                  loadAdminEvents();
                }}
                onStatus={changeStatus}
                onAdminEvents={loadAdminEvents}
                onReview={setReviewEventId}
              />
              {reviewEventId && (
                <AdminReviewModal
                  token={token}
                  eventId={reviewEventId}
                  onClose={() => {
                    setReviewEventId(null);
                    // D94 — verifications and bracket adds happened in the
                    // queue, so refresh the cards' counts when the desk closes it.
                    loadAdminEvents();
                  }}
                />
              )}
            </>
          ) : (
            <p className="faint">{t("Signing you in…")}</p>
          )}
        </div>
      </main>
    </>
  );
}
