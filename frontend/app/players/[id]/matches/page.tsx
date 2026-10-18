"use client";

// Another player's whole season in one list (R11.2). Reached from "All matches"
// on their card; the same component and endpoint as /me/matches, with nothing
// to edit because you are not them. Login-only like every profile (R11.4).

import { useParams } from "next/navigation";
import { Navbar } from "@/components/navbar";
import { PlayerProfile } from "@/components/profile";
import { useRequireAuth } from "@/lib/session";

export default function PlayerMatchesPage() {
  const { account } = useRequireAuth();
  const params = useParams<{ id: string }>();
  const id = typeof params?.id === "string" ? params.id : "";

  return (
    <>
      <Navbar />
      {account && id ? (
        <PlayerProfile userId={id} view="history" />
      ) : (
        <div className="page-wrap">
          <p className="faint" style={{ padding: "40px 0" }}>
            {id ? "Signing you in…" : "Loading…"}
          </p>
        </div>
      )}
    </>
  );
}
