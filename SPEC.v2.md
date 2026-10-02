# Beytenzorg — Spec v2 (leaderboard-first)

> Supersedes `SPEC.md` (the Phase 0 sketch — archived in the repo for reference).
> Status: **draft for review**. Development stays spec-driven: every requirement
> `R*` gets acceptance criteria `AC-*`, and tests are written before implementation.
>
> Scope note: this document is authoritative for the leaderboard/RP surface
> (R8–R10) and the tournament-day flow. The implemented but not-yet-restated
> requirements — auth (R1), seasons/events (R2), registration (R3), deck
> check-in (R4/R5), Challonge add (R6) and the parts catalog (R7) — still live in
> `SPEC.md`; they move here as they are revised.

---

## 1. Purpose

A **leaderboard-first** web app for the Beytenzorg Beyblade X community.

1. The **public homepage is the season leaderboard** — Rank Points, percentile
   bands, top 10 highlighted. No login required.
2. Everything else (registration, deck check-in, match history, admin) needs an account.
3. On tournament day the app replaces the paper flow: register on your phone, set
   your deck and upload one deck photo, get verified and paid at the desk, then
   show your QR — the admin scans it to open your registration and add you to the
   Challonge bracket.

---

## 2. Actors & Roles

| Role | Can do |
|---|---|
| **Participant** | Register/login (unique username); register for an open event; set the deck (parts) and upload one deck photo; generate the check-in QR once accepted; view the leaderboard, own RP and match history. |
| **Admin** | Everything a participant can, plus: create/manage seasons and events; open/close registration; accept a registration (deck verified + paid); run the Challonge add by scanning a QR; manage the parts catalog; trigger Challonge sync; **grant the admin role to another account** (R1.6). |

**Bootstrap:** the first account to register becomes admin while no admin exists.
From then on an **existing admin grants the role in-app** (R1.6) — so handing
over the keys is never a database edit. The role rides in the token, so a
promoted user sees the admin tab after signing in again, and the **last
remaining admin cannot be demoted**: that would lock everyone out, and only
direct database access could undo it. An `ADMIN_EMAILS` allowlist was
considered and dropped (D38).

---

## 3. Glossary

- **Rank Points (RP)** — the single public rating number. Standard Elo internally (divisor 400).
- **Season** — a competitive window of **~3 months**. RP and calibration reset at its start.
- **Tournament (event)** — one tournament day inside a season. Yields **≥8 rated matches per participant** — enough to complete RP calibration in a single tournament.
- **Deck** — the bey(s) a participant brings; each **bey = 1 Blade + 1 Ratchet + 1 Bit** (parts from the catalog).
- **Format (G)** — the event rule for how many beys each player registers (`1G`/`3G`/`4G`/`5G`).
- **Calibration** — a player's RP is hidden until they have played **≥8 rated matches** (one tournament). There is **no separate leaderboard window**: bands render from the first calibrated player (D24).
- **Band** — the percentile group a calibrated player sits in: **Top 20%**, **Top 60%**, then **Participant** (the remainder, with no award).
- **Guest** — a Challonge participant with **no account linked to it**, i.e. no registration carrying its Challonge participant id (D34/D37 — never matched by name). Anchored at base RP, never tracked, never calibrated, never on the leaderboard — but their opponent still moves.

---

## 4. Tournament-day flow (core loop)

1. **Admin opens registration** for the day's event.
2. **Participant one-click registers** (account required).
3. **Participant sets the deck** — exactly `deck_size` beys (parts) **and** uploads **one photo of the whole deck**.
4. **At the desk** the admin performs the physical bey check and collects payment (cash or transfer — recorded by hand; there is no payment integration, D28).
5. If both are fine, the admin **accepts** in the web — one action that records *paid* + *deck verified*.
6. The **participant shows a QR** (a link carrying their proof code), the **admin scans it** → that registration opens in the review queue, and the admin **adds them to the Challonge bracket**. Working the queue and typing the code still work; the scan just skips the search (D39).

Rules:
- The QR is unavailable until the admin **accepts** the registration (paid + deck verified).
- **Deck lock** at bracket start. Before the lock, a deck change **flags the registration for re-scan** (it is never auto-removed from Challonge). After the lock only the deck **photo** may be replaced (same part, different colour) and the admin re-verifies.
- No payment integration: *mark paid* is a manual admin button.

---

## 5. Leaderboard (public homepage)

- Lists **RP-calibrated players only**, sorted by RP descending.
- **Two awarded bands** by RP percentile — **Top 20%** and **Top 60%** — then everyone else in the **Participant** band, which carries **no award**. The top-3 band was removed.
- **The top 10 ranks are highlighted** (podium/emphasis styling) regardless of band.
- Each row: rank, username, RP, W–L. Bands appear as section headers.
- Band sizing: top band = `ceil(20% × N)`, next up to `ceil(60% × N)`, remainder last. **No minimum pool** — a band appears from a single calibrated player, and every band holds at least one player once `N ≥ 3`.
- Public, served by `GET /api/leaderboard` (no token). A signed-in visitor's own row is **highlighted** (lime tint + a `you` chip) — it is not reordered to the top.

---

## 6. Rank Points

- **Elo** (the standard curve — not compressed), **season-only**, base **1200**.
- **Progressive K.** K ramps linearly from **40 → 24 across the 8-game calibration window** — one integer per game: **40, 38, 35, 33, 31, 29, 26, 24** — then holds at **24**. The ramp and the player-calibration window are the same parameter: the 8th game is the first at the floor, and calibration completes with it. Calibration never exceeds **10 games**. No further decay stage.
- Constants: divisor **400** (so a 200-point gap ≈ a 76% expected win), base **1200**, **floor 1000, no ceiling**. Ratings cannot fall below the floor; there is no cap, because the season reset — not a ceiling — is what prevents runaways.
- Only **completed matches on rated events** count. Challonge stays the bracket tool and the source of match results; sync is **admin-triggered**. Every event managed in the app is rated (D36), so this is a property of the pipeline rather than a per-event decision.

---

## 7. Calibration

- **Player:** RP is hidden until **≥8 rated matches** — i.e. after one tournament. This is exactly the window the K ramp spans.
- **Leaderboard:** no event threshold — a band renders as soon as one player is calibrated, and a late joiner lands wherever their RP sorts them, not at the bottom by default.
- The player window resets at the start of each season.

---

## 8. Requirements — Rank Points engine (`internal/rating`)

The engine is a **pure function** over one player's season state: no storage, no
network, no clock. Tests live in `backend/internal/rating/rating_test.go`.

| # | Requirement |
|---|---|
| R8.1 | Given a player's rating and an opponent's rating, compute the expected score `E = 1 / (1 + 10^((R_opp − R)/400))`, and apply one game's result `Δ = K · (S − E)` with `S ∈ {1, 0.5, 0}`. |
| R8.2 | The K-factor for a player's *n*-th rated game of the season ramps **40 → 24 across the 8-game calibration window** — one integer per game (40, 38, 35, 33, 31, 29, 26, 24) — then holds at 24. The ramp length and the calibration window are the same parameter. |
| R8.3 | Ratings are clamped at the **floor of 1000** and never fall below it. There is no ceiling. |
| R8.4 | A player is **calibrated** (and therefore leaderboard-eligible) once they have played **≥8** rated games this season. |
| R8.5 | A game between two tracked players scores **both** sides against the other's **pre-match** rating, so neither delta depends on argument order; each side uses **its own** K. |
| R8.6 | A **guest** opponent (D34) plays at the anchor rating (1200). The guest is never tracked or calibrated; the tracked player's result is scored normally against 1200. |

**Acceptance criteria**

- **AC-R8.1** — `Expected(1200,1200) = 0.5`; `Expected(1400,1200) ≈ 0.760`; `Expected(a,b) + Expected(b,a) = 1`. An established player (K=24) winning at even ratings gains exactly 12; losing drops exactly 12; a draw leaves the rating unchanged and records a draw.
- **AC-R8.2** — `K(n)` for `n = 0…7` yields `40, 38, 35, 33, 31, 29, 26, 24`, and `K(n) = 24` for every `n ≥ 8`. A player's **first** game is scored at K=40. `K(CalibrationGames−1) = 24` (the last uncalibrated game is already at the floor), and `Calibrated(CalibrationGames−1)` is false while `Calibrated(CalibrationGames)` is true.
- **AC-R8.3** — a player at the floor who loses stays at exactly 1000; a player just above the floor whose loss would cross it is clamped up to 1000.
- **AC-R8.4** — `Calibrated(7) = false`, `Calibrated(8) = true`.
- **AC-R8.5** — `ApplyPair` on two equal established players moves them by +12/−12; with a rookie (K=40) against a veteran (K=24), the rookie moves 20 and the veteran 12 in the same game.
- **AC-R8.6** — `GuestRating = BaseRating`; a tracked player beating a guest at 1200 gains 12 (established) and the guest anchor is unmodified; a player winning all 8 calibration games against guests rises monotonically, clears 1300, and ends calibrated.

---

## 9. Requirements — Standings & leaderboard (`internal/standings`)

The service folds results into season ratings and serves the public board. It
owns the seam between the pure engine and persistence: the store gains
`GetPlayerRating`, `ListSeasonRatings`, `RecordMatch`, `GetMatchByExternalID`
and `ListMatchesBySeason` (both a Postgres and an in-memory implementation), and
the HTTP surface is `GET /api/leaderboard`.

| # | Requirement |
|---|---|
| R9.1 | Record one completed rated match: score both tracked sides through the engine and persist the resulting ratings together with the match. A side with no account is a **guest** (D34) — anchored at base RP and never given a rating row. |
| R9.2 | Applying the same `(source, external id)` twice changes nothing, and the match plus both ratings land together or not at all — an admin-triggered sync is safe to re-run. |
| R9.3 | Serve a season's leaderboard: **RP-calibrated players only**, RP descending, in three bands — Top 20%, Top 60%, and **Participant** (unawarded) — with the **top 10** ranks flagged. |
| R9.4 | The leaderboard endpoint is **public** (no token) and defaults to the current season when `season_id` is omitted. |

**Acceptance criteria**

- **AC-R9.1** — a first-game win between two new accounts on the season's base rating scores 1220 / 1180 with W–L recorded, and both match and ratings are readable afterwards. A match with a guest side moves only the tracked player (1180 on a loss), and no rating row exists for the guest.
- **AC-R9.2** — re-applying a match with the same external id reports *not applied*, returns the already-recorded result, and leaves the ratings at a single game's worth. A match with no external id is never deduplicated.
- **AC-R9.3** — with `N = 12` calibrated players the bands hold `ceil(20%·N) = 3`, `ceil(60%·N) − 3 = 5` and the remaining 4; ranks 1–10 are flagged and 11–12 are not. Bands always partition the pool, and once `N ≥ 3` no band is empty. Only calibrated players are listed, and they alone form the percentile pool. Equal RP is ordered by username so the board never reshuffles.
- **AC-R9.4** — an anonymous `GET /api/leaderboard` returns 200 with the current season; an empty season returns 200 with three empty bands; an unknown `season_id` returns 404.

---

## 10. Requirements — Challonge result sync (`internal/ratingsync`)

Challonge stays the bracket tool and the source of match results (D4); the sync
is **admin-triggered**. The service reads the event's already-resolved match list
(R6.6), links each participant back to an account through the registration the QR
add wrote (`ChallongeParticipantID`, R6), and feeds each finished match to
`standings.ApplyResult`. HTTP surface: `POST /api/admin/events/{id}/sync-ratings`.

| # | Requirement |
|---|---|
| R10.1 | Sync an event's **finished** matches into the season's RP: for each match in state `complete` with two known sides and a decided winner, score it through the standings service under `(source "challonge", the Challonge match id)`. |
| R10.2 | A participant is linked to an account **only** by the Challonge participant id on one of the event's registrations. A participant with no such registration is a **guest** (D34) — anchored at base RP, never tracked — and is reported to the admin; the tracked opponent still moves. |
| R10.3 | The sync is **idempotent**, so re-running it after a bracket changes never rates a match twice. Matches that cannot move RP — a bye, a finished match with no decided winner, a guest-vs-guest pairing — are **skipped** and counted, never recorded. |
| R10.4 | A run reports the bracket link, total and completed matches, newly applied, already rated, skipped, the distinct players whose RP moved, and the guest names. An event with **no bracket** is an empty summary, not an error. |

**Acceptance criteria**

- **AC-R10.1** — one finished match between two linked first-time players moves them to 1220/1180 and is readable afterwards with source `challonge` and the Challonge match id; a match still `open` is not counted as completed and moves nothing.
- **AC-R10.2** — an unlinked participant appears in `guests`, gets no rating row, and the linked opponent still moves (losing to the guest drops them to 1180). Only the Challonge participant id links an account, so a participant added to the bracket by hand is a guest rather than a guess.
- **AC-R10.3** — a second run of the same bracket reports `already_rated` with `applied = 0` and leaves the ratings at a single game's worth; byes, undecided matches and guest-vs-guest matches count toward `skipped` and create no row.
- **AC-R10.4** — the route is admin-only (401 anonymous, 403 non-admin) and an unknown event is 404; an event with no bracket returns an empty summary with no error.

---

## 11. Decision log

**Carried forward (still in force):** D1 (Next.js frontend), D2 (Go + Postgres), D4 (Challonge stays the bracket tool), D5 (event creation), D6 (photo-first check-in), D7 (accept is one admin action covering *paid* + *verified* — the code keeps a single `confirm`, no separate flags), D8 (WhatsApp — deferred), D11 (Beyblade X parts model, unique username), D19 (Challonge v2.1 via `CHALLONGE_API_KEY`).

**Superseded:** D3 (Azure → the free-tier stack: Vercel + Northflank + Neon), D13 (naming → **RP**), D14 (≥5 matches → 8-game calibration + percentile bands), D15 (two-stage bracket detail — deferred), D16 (no QRIS integration; manual mark-paid), D17/D18 (deck model — refined by D27).

**New:**

| # | Decision |
|---|---|
| D20 | **Leaderboard-first.** The public homepage is the season leaderboard; login is required for everything else. |
| D21 | The player-facing rating is **Rank Points (RP)**; the engine underneath is standard Elo (divisor 400 — D33). |
| D22 | A season is **~3 months**; RP and calibration reset to base **1200** at season start. |
| D23 | **One calibration:** a player's RP is hidden until **≥8 rated matches**. Bands have no separate seeding window — they render from the first calibrated player. |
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
| D34 | **Guests.** A Challonge participant with **no account linked** (nothing carries its Challonge participant id — never a name match, D37) is anchored at base **1200**: never tracked, never calibrated, never on the leaderboard — but the tracked opponent's result is still scored against 1200, and those games count toward the opponent's calibration. |
| D35 | The unawarded third band is labelled **Participant** and carries `awarded: false`, so the leaderboard always renders as three sections. |
| D36 | **Every event managed in the app is rated.** `is_rated` defaults to **true** and is no longer an admin choice — an unrated event is played in plain Challonge, where its matches never reach us, so the rating pipeline only ever sees rated events. The field and column stay (an unrated event is not worth a destructive migration), and no code enforces the flag: a guard that can never fail is worse than none. Test events go in a throwaway season instead. |
| D37 | **Results sync is admin-triggered and idempotent, keyed on the Challonge match id.** A bracket participant links to an account only through the `ChallongeParticipantID` the QR add writes — there is no name matching, so a hand-added participant is a guest (D34) rather than a guess that could double-count a registered account. |
| D38 | **An existing admin grants the admin role in-app** (`GET /api/admin/users`, `PATCH /api/admin/users/{id}`), replacing the `ADMIN_EMAILS` allowlist this spec used to propose. An env allowlist needs a redeploy per change and owns the league from outside the app; the in-app grant is immediate, visible in the user list, and needs no infrastructure. The bootstrap rule still makes the first account the admin. Two guards: the **last admin cannot be demoted**, and the role is only re-read from the token, so a promoted user signs in again. |
| D39 | **The desk QR is a link, not a scanner.** The participant's QR encodes `…/?scan=<proof code>`; the admin's own camera app opens it and the app resolves the code to that registration in the review queue (R5.5). So there is no camera library, no permission prompt, and no in-app scanner — and the proof code stays a readable identifier, because the admin can still type it or work the queue by hand. The code is not a secret for the same reason: the only action it leads to is admin-gated and already idempotent. |

---

## 12. Roadmap

| Phase | Scope | Status |
|---|---|---|
| **RP engine** | Pure Elo engine — curve, progressive K, floor, calibration, guests (R8) | **done** (`internal/rating`) |
| **Standings** | Rank Points storage (per season), rated-match recording, band assignment, `GET /api/leaderboard` (R9) | **done** (`internal/standings`) |
| **Homepage** | The public homepage *is* the leaderboard — bands, top 10, own row highlighted; signing in is opt-in (D20) | **done** |
| **Core loop** | Auth, seasons/events, open registration, deck + deck photo, admin accept, QR scan → Challonge add | **done** — the **deck lock** (D27) is specified but not built |
| **Results sync** | Challonge's finished matches → RP, admin-triggered + idempotent (R10) | **done** (`internal/ratingsync`) |
| **Backlog** | Caste/guard & challenge matches, tournament summary, QRIS, AI part recognition, WhatsApp forward | later |

---

## 13. Open questions

1. **[open — currently login-only]** Is **match history** public or login-only?
   `GET /api/events/{id}/matches` requires an account today (R6.6 in `SPEC.md`),
   while the spec calls results "public". Decide whether to drop the token
   requirement.
2. **[open]** The **deck lock** (D27) is specified but not built. Build it, or
   drop it and let decks stay editable until the bracket starts?

*Closed:* the leaderboard pool (the earlier "badge window" conflict) — the pool
is **RP-calibrated players** only, no separate window (D24/D25/R9.3); the QR
lifetime — it need not be single-use, since the only thing it leads to is an
admin-gated, already-idempotent action (D39); the `is_rated` gate — settled by
D36.
