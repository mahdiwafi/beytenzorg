"use client";

// The whole season in one list (R11.2). Same data as the card on /me — the
// endpoint is the same call — with the search and the result filters on it,
// which is all the page adds.

import { Navbar } from "@/components/navbar";
import { PlayerProfile } from "@/components/profile";
import { useT } from "@/lib/i18n";
import { useRequireAuth } from "@/lib/session";

export default function MatchesPage() {
  const { account } = useRequireAuth();
  const { t } = useT();

  return (
    <>
      <Navbar />
      {account ? (
        <PlayerProfile userId={account.id} own view="history" />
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
