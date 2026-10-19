"use client";

// Anybody else's card, reached by tapping a row on the board (R9.3). Same
// component as /me and the same endpoint (R11.1) — the only difference is that
// there is nothing to edit, so the avatar control is not rendered.
//
// Login-only, like every profile (R11.4): the guard sends a visitor to /login
// carrying the player's URL, so the tap that started on the public board ends on
// the profile rather than at the front door.

import { useParams } from "next/navigation";
import { Navbar } from "@/components/navbar";
import { PlayerProfile } from "@/components/profile";
import { useT } from "@/lib/i18n";
import { useRequireAuth } from "@/lib/session";

export default function PlayerPage() {
  const { account } = useRequireAuth();
  const { t } = useT();
  const params = useParams<{ id: string }>();
  const id = typeof params?.id === "string" ? params.id : "";

  return (
    <>
      <Navbar />
      {account && id ? (
        <PlayerProfile userId={id} own={account.id === id} />
      ) : (
        <div className="page-wrap">
          <p className="faint" style={{ padding: "40px 0" }}>
            {t(id ? "Signing you in…" : "Loading…")}
          </p>
        </div>
      )}
    </>
  );
}
