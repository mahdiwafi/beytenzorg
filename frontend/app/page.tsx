import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { Board } from "@/components/board";
import { Navbar } from "@/components/navbar";
import { getLeaderboard } from "@/lib/server-api";

// The board is the site's front door (D63) and the only page a visitor without
// an account can read in full.
//
// It is rendered on the server, so a shared link opens on standings rather than
// a spinner. `force-dynamic` keeps the build from baking in whatever the API
// happened to answer at build time (the free-tier host sleeps), while the fetch
// itself is still cached for 30s (D59) — a burst of tournament-day visitors
// costs one query per window, not one each.

export const dynamic = "force-dynamic";

export const metadata: Metadata = {
  title: "Beytenzorg — season leaderboard",
  description: "Rank Points, percentile bands and this season's top players.",
};

export default async function BoardPage({
  searchParams,
}: {
  searchParams: Promise<{ scan?: string }>;
}) {
  // A desk QR written before D48 encoded `/?<scan code>` and a link like that
  // may still be in a WhatsApp thread or a printed card. Forward it to the desk
  // page rather than land on the board and silently drop the code.
  const { scan } = await searchParams;
  if (scan) redirect(`/scan?code=${encodeURIComponent(scan)}`);

  const board = await getLeaderboard();
  return (
    <>
      <Navbar />
      <Board board={board} />
    </>
  );
}
