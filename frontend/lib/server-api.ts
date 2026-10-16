// Server-side reads for the public pages.
//
// The browser goes through the /api/* proxy (app/api/[...path]/route.ts), but a
// server component cannot call its own origin, so it talks to the backend
// directly. Two rules for everything in here:
//
//  1. A public page must render even when the API does not answer. The free-tier
//     host sleeps, and the first call after a spin-down can take a minute, so
//     every read has a short deadline and returns null instead of throwing into
//     the render — the page then shows its own "could not load" state.
//  2. Nothing here may need a token. These are the pages a stranger sees (D63).

import type { Leaderboard } from "@/lib/api";

const backend = process.env.BACKEND_INTERNAL_URL || "http://localhost:8080";
const TIMEOUT_MS = 9000;

export async function getLeaderboard(seasonId?: string): Promise<Leaderboard | null> {
  const query = seasonId ? `?season_id=${encodeURIComponent(seasonId)}` : "";
  try {
    const res = await fetch(`${backend}/api/leaderboard${query}`, {
      // D59: the board only moves when an admin syncs a finished bracket, so a
      // short revalidate is plenty — and it keeps a burst of visitors off the
      // database on tournament day.
      next: { revalidate: 30 },
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    if (!res.ok) return null;
    return (await res.json()) as Leaderboard;
  } catch {
    return null;
  }
}
