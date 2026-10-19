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
//  2. Nothing here may need a token. These are the pages a stranger sees (D63);
//     D76 keeps the board read on the latest season for that reason.

import type { Leaderboard } from "@/lib/api";

const backend = process.env.BACKEND_INTERNAL_URL || "http://localhost:8080";
const TIMEOUT_MS = 9000;

// The default board only (the admin's pin, or the date-based current season —
// D77). A server component has no session, and D76 makes naming a season
// account-only, so this read never passes `season_id`; the signed-in dropdown
// fetches another season client-side with its token.
export async function getLeaderboard(): Promise<Leaderboard | null> {
  try {
    const res = await fetch(`${backend}/api/leaderboard`, {
      // D59: the backend already memoizes the rendered board per season and
      // clears it only on a rebuild, so this layer must not keep a second
      // copy. A stale entry here outlives a backend deploy and can pair the
      // new board UI with an old payload shape (which renders as an empty
      // board). Always ask the snapshot itself; it is already cheap.
      cache: "no-store",
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    if (!res.ok) return null;
    return (await res.json()) as Leaderboard;
  } catch {
    return null;
  }
}
