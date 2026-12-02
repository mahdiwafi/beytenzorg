"use client";

// /me/registrations — your events, your desk card (R3/R4/R5).
//
// This URL used to hold the whole signed-in app; that was an accident of the
// board being a tab of it. The app is three screens now (/events, this one,
// /admin), each with its own URL, and the navbar carries all three (D63).

import { useEffect, useState } from "react";
import { Navbar } from "@/components/navbar";
import { FamilyRegistrationsCard } from "@/components/family";
import { MyPanel } from "@/components/registrations";
import { ApiAuthError, myRegistrations, RegistrationView } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { failureMessage } from "@/lib/failure";
import { signOut, useRequireAuth } from "@/lib/session";

export default function MyRegistrationsPage() {
  const { token, account } = useRequireAuth();
  const { t } = useT();
  const [registrations, setRegistrations] = useState<RegistrationView[]>([]);
  const [notice, setNotice] = useState("");

  useEffect(() => {
    if (!token) return;
    let alive = true;
    async function load() {
      try {
        const regs = await myRegistrations(token!);
        if (alive) setRegistrations(regs.registrations);
      } catch (err) {
        if (!alive) return;
        if (err instanceof ApiAuthError) signOut();
        else setNotice(failureMessage(err, t, t("Could not load your registrations.")));
      }
    }
    load();
    return () => {
      alive = false;
    };
  }, [token, t]);

  // The deck card calls this after it submits beys or a photo, so the list
  // reflects what the server now holds.
  async function refresh() {
    if (!token) return;
    try {
      const regs = await myRegistrations(token);
      setRegistrations(regs.registrations);
    } catch (err) {
      if (err instanceof ApiAuthError) signOut();
    }
  }

  if (!token || !account) {
    return (
      <>
        <Navbar />
        <main className="app">
          <p className="faint">{t("Signing you in…")}</p>
        </main>
      </>
    );
  }

  return (
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          {notice && <p className="alert alert--err">{notice}</p>}
          <FamilyRegistrationsCard token={token} onChanged={refresh} />
          <MyPanel registrations={registrations} token={token} onChanged={refresh} />
        </div>
      </main>
    </>
  );
}
