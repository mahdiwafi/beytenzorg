# Beytenzorg — Spec v2 (leaderboard-first)

> Supersedes `SPEC.md` (the Phase 0 sketch — kept in the repo for reference).
> Status: **draft for review**. Development stays spec-driven: every requirement
> `R*` gets acceptance criteria `AC-*`, and tests are written before implementation.

---

## 1. Purpose

A **leaderboard-first** web app for the Beytenzorg Beyblade X community.

1. The **public homepage is the season leaderboard** — Rank Points, percentile
   bands, top 10 highlighted. No login required.
2. Everything else (registration, deck check-in, match history, admin) needs an account.
3. On tournament day the app replaces the paper flow: register on your phone, set
   your deck and upload one deck photo, get verified and paid at the desk, then
   get added to the Challonge bracket by having your QR scanned.

---

## 2. Actors & Roles

| Role | Can do |
|---|---|
| **Participant** | Register/login (unique username); register for an open event; set the deck (parts) and upload one deck photo; generate the check-in QR once accepted; view the leaderboard, own RP and match history. |
| **Admin** | Everything a participant can, plus: create/manage seasons and events; open/close registration; accept a registration (deck verified + paid); run the Challonge add by scanning a QR; manage the parts catalog; trigger Challonge sync. |

**Bootstrap:** the first account to register becomes admin while no admin exists.
In a public deployment set `ADMIN_EMAILS` so the league isn't owned by whoever
registers first.

---

## 3. Glossary

- **Rank Points (RP)** — the single public rating number. Compressed Elo internally.
- **Season** — a competitive window of **~3 months**. RP and calibration reset at its start.
- **Tournament (event)** — one tournament day inside a season. Yields **≥8 rated matches per participant** — enough to complete RP calibration in a single tournament.
- **Deck** — the bey(s) a participant brings; each **bey = 1 Blade + 1 Ratchet + 1 Bit** (parts from the catalog).
- **Format (G)** — the event rule for how many beys each player registers (`1G`/`3G`/`4G`/`5G`).
- **Calibration** — two independent windows: *player* (RP hidden until ≥7 rated matches) and *leaderboard* (bands seeded after 2–3 events).
- **Band** — the percentile group a calibrated player sits in: **top 20%**, **top 60%**, **top 100%**.

---

## 4. Tournament-day flow (core loop)

1. **Admin opens registration** for the day's event.
2. **Participant one-click registers** (account required).
3. **Participant sets the deck** — exactly `deck_size` beys (parts) **and** uploads **one photo of the whole deck**.
4. **At the desk** the admin performs the physical bey check and collects payment (cash or QRIS).
5. If both are fine, the admin **accepts** in the web → sets *deck verified* + *paid*.
6. The **participant generates a QR**, the **admin scans it** → the participant is **added to the Challonge bracket**.

Rules:
- The QR is unavailable until **both** flags are set.
- **Deck lock** at bracket start. Before the lock, a deck change **flags the registration for re-scan** (it is never auto-removed from Challonge). After the lock only the deck **photo** may be replaced (same part, different colour) and the admin re-verifies.
- No payment integration: *mark paid* is a manual admin button.

---

## 5. Leaderboard (public homepage)

- Lists **RP-calibrated players only**, sorted by RP descending.
- **Two awarded bands** by RP percentile — **Top 20%** and **Top 60%** — then the remaining players, who carry **no award**. The top-3 band was removed.
- **The top 10 ranks are highlighted** (podium/emphasis styling) regardless of band.
- Each row: rank, username, RP, W–L. Bands appear as section headers.
- Band sizing: top band = `ceil(20% × N)`, next up to `ceil(60% × N)`, remainder last. **No minimum pool** — a band appears from a single calibrated player, and every band holds at least one player once `N ≥ 3`.
- Public. A signed-in visitor additionally sees their own row pinned.

---

## 6. Rank Points

- **Elo** (the standard curve — not compressed), **season-only**, base **1200**.
- **Progressive K.** K ramps linearly from **40 → 24 across the 8-game calibration window** — one integer per game: **40, 38, 35, 33, 31, 29, 26, 24** — then holds at **24**. The ramp and the player-calibration window are the same parameter: the 8th game is the first at the floor, and calibration completes with it. Calibration never exceeds **10 games**. No further decay stage.
- Constants: divisor **400** (so a 200-point gap ≈ a 76% expected win), base **1200**, **floor 1000, no ceiling**. Ratings cannot fall below the floor; there is no cap, because the season reset — not a ceiling — is what prevents runaways.
- Only **completed matches on rated events** count. Challonge stays the bracket tool and the source of match results; sync is **admin-triggered**.

---

## 7. Calibration

- **Player:** RP is hidden until **≥8 rated matches** — i.e. after one tournament. This is exactly the window the K ramp spans.
- **Leaderboard:** bands are **seeded after 2–3 events**. Anyone joining later calibrates on RP, then enters at the **lowest band**.
- Both calibrations reset at the start of each season.

---

## 8. Decision log

**Carried forward (still in force):** D1 (Next.js frontend), D2 (Go + Postgres), D4 (Challonge stays the bracket tool), D5 (event creation), D6 (photo-first check-in), D7 (accept = paid + verified in one action — split into separate flags by D26/D28), D8 (WhatsApp — deferred), D11 (Beyblade X parts model, unique username), D19 (Challonge v2.1 via `CHALLONGE_API_KEY`).

**Superseded:** D3 (Azure → the free-tier stack: Vercel + Northflank + Neon), D13 (naming → **RP**), D14 (≥5 matches → 7-game calibration + percentile bands), D15 (two-stage bracket detail — deferred), D16 (no QRIS integration; manual mark-paid), D17/D18 (deck model — refined by D27).

**New:**

| # | Decision |
|---|---|
| D20 | **Leaderboard-first.** The public homepage is the season leaderboard; login is required for everything else. |
| D21 | The player-facing rating is **Rank Points (RP)**; the engine underneath remains compressed Elo. |
| D22 | A season is **~3 months**; RP resets to base **1200** and both calibrations reset at season start. |
| D23 | **Two calibrations:** player (RP hidden until ≥8 rated matches) and leaderboard (bands seeded after 2–3 events). |
| D24 | **Two awarded bands** by RP percentile — labelled **Top 20%** and **Top 60%** — then the remainder with **no award**. Top-3 band removed; **top 10 ranks highlighted**; no minimum pool, ≥1 player per band. |
| D25 | The percentile pool is **RP-calibrated players**; the leaderboard lists only calibrated players. |
| D26 | **Tournament-day flow:** open registration → one-click register → deck (parts) + one deck photo → desk check + payment → **admin accepts** (verified + paid) → **participant generates QR, admin scans → Challonge add**. |
| D27 | **Deck lock** at bracket start. Before the lock, a change flags for re-scan (never auto-removed from Challonge); after the lock, **photo-only** replacement (same part, different colour) with admin re-verification. |
| D28 | No payment integration. "Mark paid" is a manual admin button; the Challonge add requires both *verified* and *paid*. |
| D29 | The **combo list** feature is dropped; a post-tournament **summary** (including decks) is backlog. |
| D30 | The **caste/guard/border-challenge** system is **deferred** to backlog. For now, bands are computed from RP alone — no challenges. |
| D31 | Deferred to backlog: QRIS, AI part recognition, WhatsApp forward, guard/challenge matches. |
| D32 | **Progressive K:** K ramps **40 → 24** across the 8-game calibration window, then holds at 24 — replacing the 40-then-24 step. Calibration never exceeds 10 games. |
| D33 | **RP constants:** divisor **400** (standard curve), base **1200**, **floor 1000**, **no ceiling** — the season reset is the anti-runaway mechanism, not a cap. |

---

## 9. Roadmap

| Phase | Scope | Status |
|---|---|---|
| **Core loop** | Public leaderboard (RP + bands + top 10), auth, seasons/events, open registration, deck + deck photo, admin accept, QR scan → Challonge add, Challonge match sync → RP | next |
| **Backlog** | Caste/guard & challenge matches, tournament summary, QRIS, AI part recognition, WhatsApp forward | later |

---

## 10. Open questions

1. Does a **rated** flag still gate which events feed RP? (Old `is_rated`.)
2. Is **match history** public or login-only?
3. During the *badge*-calibration window, is the pool "played ≥1 game" or "RP-calibrated"? (The earlier answers conflicted.)
4. Is the **QR single-use / expiring**, or idempotent per registration?
