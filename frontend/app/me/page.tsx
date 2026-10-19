"use client";

// Your own card and history (R11) — the /me the navbar points at. Sign-in only,
// like everything except the board (D63), and a plain `useRequireAuth` guard is
// the whole of the access control: the profile endpoint refuses anyone without
// a token anyway, and the API is the authority.

import { Navbar } from "@/components/navbar";
import { PlayerProfile } from "@/components/profile";
import { useT } from "@/lib/i18n";
import { useRequireAuth } from "@/lib/session";

export default function MePage() {
  const { account } = useRequireAuth();
  const { t } = useT();

  return (
    <>
      <Navbar />
      {account ? (
        <PlayerProfile userId={account.id} own />
      ) : (
        <div className="page-wrap">
          <p className="faint" style={{ padding: "40px 0" }}>
            {t("Signing you in…")}
          </p>
        </div>
      )}
    </>
  );
}
