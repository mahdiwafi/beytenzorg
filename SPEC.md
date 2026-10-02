# Beytenzorg — Registration, Bey Check-in & Rating System

> **ARCHIVED — Phase 0 sketch, kept for history.** The current spec is
> [`SPEC.v2.md`](SPEC.v2.md). This file is still the *only* home of the
> implemented requirements **R1–R7** (auth, seasons/events, registration, deck
> check-in, Challonge add, catalog) until they are restated in v2 — but its
> **rating sections are superseded and should not be followed**: the live
> engine uses divisor **400**, base **1200**, **floor 1000, no ceiling**,
> progressive K **40→24** over **8** games, and **RP** naming (§4 D13/D14, §8
> below say divisor 250, K 40-then-24, bounds [1000,1400], ≥5 matches — all
> replaced by D32/D33). The `ADMIN_EMAILS` bootstrap note in §2 is likewise
> replaced by D38 (in-app admin grant).
>
> Spec-Driven Development · Phase 0 deliverable · Last updated: 2026-09-02

---

## 1. Purpose

Software for the **Beytenzorg** Beyblade X community that:
1. Lets participants **register** for events with account/username, **declare the parts of each bey in their deck and upload ONE photo of the whole deck**, and get **proof of registration**.
2. Lets admins **confirm payment (offline/direct) and verify the bey from their own device**, forward the verified photo to a **WhatsApp record**, and add the participant to the **Challonge** bracket (Challonge stays the bracket tool — not replaced).
3. Pulls finished match results from Challonge and rates each match **chess-style (Elo)** into a **season-only rating** that resets every 4–6 months and is kept **compressed near 1200** (no runaway 1600-vs-900 gaps).

---

## 2. Actors & Roles

| Role | Can do |
|---|---|
| **Participant** (any user) | Register/login (**Google SSO or email+password**) with a **unique username**; view events; register for an event; declare each bey's parts and upload one deck photo; see proof code once confirmed; view own rating + season history; view leaderboards. |
| **Admin** | Everything a participant can, **plus**: create/manage seasons and events with **price** and Challonge linkage; review/confirm registrations (mark paid + verify bey from device, request retake, or record parts/capture the deck photo themselves); run the two-stage tournament flow (add to bracket, create stage 2, seed); trigger **Challonge sync** and rating updates; manage the parts catalog. An admin may also register/participate. |

**First admin bootstrap:** if zero admins exist, the first account to register becomes admin (config flag; optionally `ADMIN_EMAILS` env var). No manual DB edits required — works on Azure.

---

## 3. Domain Glossary

- **Bey** — a Beyblade X combination: exactly **1 Blade + 1 Ratchet + 1 Bit**.
- **Deck / Setup** — the bey(s) a participant brings to an event; recorded as one or more beys. Each bey is a **parts-only** combination (Blade + Ratchet + Bit picked from the catalog); the **whole deck is photographed once** as a single image (D18) so a 3G deck stores one picture instead of three (storage minimization). The one deck photo is what the later AI phase sees.
- **Format (G-count)** — the event-level deck rule: how many beys each player must register. `1G` = 1 bey (3 parts), `3G` = 3 beys (9 parts), `4G` = 4 beys, `5G` = 5 beys, etc. Stored as the event's `deck_size` (D17).
- **Parts catalog** — reference list of Beyblade X Blades, Ratchets, Bits.
- **Season** — a 4–6 month competitive window (e.g., `2026-1`). Every player's rating **resets to 1200** at season start. Has its own leaderboard.
- **Event** — a single tournament day within a season. Runs as a **two-stage Challonge bracket** (see §4 D15).
- **Stage 1 — Round Robin**: all participants play each other; produces a final standing.
- **Stage 2 — Double Elimination**: all participants; **upper half** of the RR standing starts in the winners bracket, **lower half** starts directly in the losers bracket.
- **Calibration** — a player's **first 5 rated matches of a season**; K=40 during this window and the player is hidden from the leaderboard until it is complete.
- **Proof code** — unique showable code/QR displayed once a registration is confirmed.

---

## 4. Decision Log (agreed)

| # | Decision |
|---|---|
| D1 | Frontend: **Next.js (React)** responsive web app — Android, PC, tablet. |
| D2 | Backend: **Go REST API** — single source of truth. DB: PostgreSQL. |
| D3 | Deploy: **Azure** free tier via CI/CD. |
| D4 | Challonge remains the bracket tool; integrate via REST API v2. Sync is **admin-triggered**. |
| D5 | Event creation: name/date/**price (IDR)**, season, optional Challonge link. If blank → system **auto-creates the Stage 1 (Round Robin) bracket** when the first registration is confirmed. |
| D6 | Check-in flow is **photo-first**: participant uploads bey photo + parts before admin confirmation; admin verifies from their device (retake or admin-captured photo allowed). |
| D7 | Admin confirmation = **mark paid (offline/direct) + verify bey** in one action. QRIS deferred (D16). |
| D8 | Verified bey photo is **forwarded to a WhatsApp record** via an adapter (mock in dev; any working send solution acceptable; real integration later). |
| D11 | Beyblade **X** format → parts model Blade/Ratchet/Bit. Auth: Google SSO **or** email+password; unique username; first-account admin bootstrap. |
| D13 | **Rating = season-only.** Resets to **1200** for every player at each season start. No career/absolute rating. Elo with a **compressed curve**: `E = 1/(1+10^((R_opp − R)/250))`. `K = 40` for the first 5 rated matches of the season (calibration), `K = 24` after. One Challonge match = one rated game. Ratings bounded to **[1000, 1400]** so nobody can fall to ~900 or run to ~1600. |
| D14 | **Season leaderboard:** lists only players with **≥5 rated matches in the current season**, sorted by season rating; others hidden. Profiles show per-season rating entries. |
| D15 | **Event format = two-stage.** Stage 1 Round Robin → Stage 2 Double Elimination. Upper half of RR standing seeds into the winners bracket; lower half seeds into the losers bracket. May map to **two linked Challonge tournaments** (details resolved in Challonge integration; both stages' completed matches feed ratings). |
| D16 | **QRIS deferred**; **AI part recognition deferred** (uses stored photos + catalog). |
| D17 | **Event format = G-count (`deck_size`)** chosen at tournament creation (default `1G`; presets 1/3/4/5G). Every participant must register **exactly `deck_size` beys** — no more (upload rejected when the deck is full) and no fewer (admin cannot confirm an incomplete deck). Bey submission, the admin review queue and capture UI all show `n/deck_size` progress. |
| D18 | **One deck photo per registration, not one per bey.** Beys are **parts-only** declarations (Blade/Ratchet/Bit); a single photo of the whole deck is uploaded separately (stored in a `registration_photos` table) to minimize storage. Uploading it (participant) or capturing it (admin on their device) flips `registered → submitted`; **confirm requires the full `deck_size` bey deck AND the deck photo**. Retake asks the participant to re-upload the deck photo. |
| D19 | **R6 "add to bracket" is an explicit admin action** (not auto-fired on confirm), so Challonge being down never blocks confirmation — a failed add returns a clear `502` and the registration stays `confirmed`/retryable (AC-R6.3). The Stage 1 bracket is a real Challonge **v2.1 (JSON:API)** tournament — the supported, non-deprecated API — authenticated as the account owner with the classic `CHALLONGE_API_KEY` via the documented headers `Authorization-Type: v1` + `Authorization: <key>` (`Content-Type: application/vnd.api+json`, `Accept: application/json`); no OAuth flow. Pure v1 is deprecated/at risk; v2 OAuth client-credentials is unsuitable server-to-server here (our app's token was read-only scoped and rejected even for reads; the proper flow needs interactive auth + write scopes + approval). Auto-created brackets omit `url` so Challonge generates a unique slug (round robin sends `round_robin_options` iterations 1 / ranking "match wins"); the returned full URL + tournament id are stored. Add-participant sends **name only** (email would create a pending invitation, not an active player). With no `CHALLONGE_API_KEY` the action fails clearly instead of silently faking an add. Events store the bracket's Challonge tournament id, registrations store the Challonge participant id. Wire-format tests lock the v2.1 headers + `data/attributes` payloads. |

---

## 5. Roadmap

| Phase | Scope | Status |
|---|---|---|
| **0** | Spec + project scaffold | ← here |
| **1** | Core loop: auth, seasons/events, registration + proof, photo-first check-in, admin confirm, WhatsApp forward, add-to-Challonge (incl. auto-create) | next |
| **2** | Ratings: Challonge sync (both stages) → compressed Elo → season leaderboards + history | later |
| **3** | QRIS payments + AI part recognition | backlog |

---

## 6. Registration Status Lifecycle

```
registered → submitted → confirmed → added_to_bracket
```

| Status | Meaning | Transition |
|---|---|---|
| `registered` | Signed up for the event. Proof code hidden. | system, on register |
| `submitted` | Participant declared the deck's bey parts (n/`deck_size`) and/or uploaded the single deck photo. | participant, from `registered` |
| `confirmed` | Admin reviewed on device and clicked confirm = **paid (offline) + bey verified**. Proof code visible. WhatsApp record sent. | admin, requires the **full `deck_size` bey deck** (parts declared, submitted or admin-recorded) **and the deck photo** |
| `added_to_bracket` | Participant added to Stage 1 (Round Robin) bracket in Challonge (auto-creating it if the event has none). | admin/system after `confirmed` |

Rules:
- Admin **cannot confirm** without the full deck (parts) **and** a deck photo — participant-uploaded **or** admin-captured during confirmation (D18).
- Admin may **request retake** (→ `submitted` + note) or **record/correct parts and capture the deck photo** themselves before confirming.
- Duplicate registration for same event+user = conflict; admin may cancel a registration (terminal `cancelled`).

---

## 7. Phase 1 — Functional Requirements & Acceptance Criteria

Tests are written against these IDs (R = requirement, AC = acceptance criterion).

### R1 Auth & accounts
- R1.1 Email+password signup/login and Google SSO; JWT session from Go.
- R1.2 Signup collects a **unique username**.
- R1.3 First-account-as-admin bootstrap (when enabled and no admins exist).
- R1.6 An existing **admin grants or revokes the admin role in-app**; the **last remaining admin cannot be demoted** (D38).
- **AC-R1.1** Given no session, when a user registers with email+password and username, then an account + valid session are returned and the username is reserved.
- **AC-R1.2** Given an unauthenticated user, when they log in via Google, then an account is created or linked and a session is returned.
- **AC-R1.3** Given a protected endpoint, when no/invalid token is sent, then API returns `401`.
- **AC-R1.4** Given two users, when the second tries to register an already-taken username, then API returns `409`.
- **AC-R1.5** Given a fresh deployment with zero admins, when the first user registers, then that user has role `admin`.
- **AC-R1.6** Given an admin, when they promote a participant, then the role is persisted, the account list shows it, and the promoted user is an admin on their next sign-in (the role rides in the token); given a participant, when they call the user-admin endpoints, then API returns `403`; given the last admin, when they demote themselves, then API returns `409`.

### R2 Seasons & events
- R2.1 Admin creates a **season** (name, start/end). Events belong to exactly one season.
- R2.2 Admin creates an event: season, name, date, location/notes, **price (IDR)**, status (`draft|open|closed|completed`), **format (`deck_size`, default 1G)** (D17), `is_rated`, optional Challonge link (Stage 1).
- R2.3 Public event list shows open/closed events of the current season.
- **AC-R2.1** Given an admin, when they create a season and an event (price set, Challonge link optional), then the event appears publicly once `open`.
- **AC-R2.2** Given a non-admin, when they call create/update season or event, then API returns `403`.
- **AC-R2.3** Given a draft event, when a participant tries to register, then API rejects with reason.

### R3 Registration + proof code
- R3.1 Logged-in participant registers for an `open` event once.
- R3.2 A unique **proof code** is generated at registration; **visible only after `confirmed`**.
- **AC-R3.1** Given an open event, when a participant registers, then a `registered` registration with a unique code is created.
- **AC-R3.2** Given a second registration for the same event+user, then API returns `409`.
- **AC-R3.3** Given a registration still `registered`/`submitted`, when the participant fetches their proof code, then it is not returned.
- **AC-R3.4** Given a `confirmed` registration, when the participant fetches their profile, then the proof code/QR is returned.

### R4 Bey deck submission (participant)
- R4.1 Participant declares, per registration, exactly the event's **`deck_size` beys** (D17); each bey = **parts only** (Blade + Ratchet + Bit from catalog). The whole deck is **photographed once** as a single image uploaded separately (D18). Status → `submitted` on the first bey or the deck photo.
- R4.2 Deck-photo upload validated (image type/size); every bey's parts validated against the catalog.
- **AC-R4.1** Given a `registered` registration, when the participant declares valid parts for ≥1 bey and uploads a valid deck photo, then status becomes `submitted` and beys + photo are stored.
- **AC-R4.2** Given an unknown catalog part id, or a non-image/oversized deck-photo upload, then API returns `422` and status is unchanged.
- **AC-R4.3** Given a `deck_size` > 1 (e.g. 3G) registration, when the participant tries to declare more than `deck_size` beys, then API returns `422` (`ErrDeckFull`) and no extra bey is stored.

### R5 Admin confirmation (paid + verify), incl. WhatsApp
- R5.1 Admin views a registration's submitted bey parts and its single deck photo on their device.
- R5.2 Admin actions: **confirm** (paid + verified), **request retake** (→ `submitted` + note), **record/correct a bey's parts** and **capture the deck photo** themselves, then confirm.
- R5.3 Confirmation requires the **full deck** (`deck_size` beys' parts declared/verified) **and a deck photo present** (D18) — a 3G event cannot be confirmed with 1–2 beys (D17).
- R5.4 On confirm, forward the single deck photo to the configured WhatsApp record (mock in dev/test).
- R5.5 The admin resolves a participant's **proof code** — scanned from their QR or typed — straight to that registration, instead of matching a username by eye in the queue (D39).
- **AC-R5.1** Given a registration in `submitted` with a full deck + deck photo, when admin confirms, then status → `confirmed` and proof code becomes visible.
- **AC-R5.2** Given a registration with no deck photo — or no beys at all — when admin attempts confirm, then API returns `422` and status is unchanged.
- **AC-R5.3** Given admin "request retake", then status reverts to `submitted` with the admin's note attached (asking for a clearer deck photo).
- **AC-R5.4** Given a successful confirm, when the WhatsApp adapter is enabled, then a send is recorded (deck photo, username, event, parts); failures log and do not block confirmation.
- **AC-R5.5** Given a non-admin, when they call confirm/retake/capture, then API returns `403`.
- **AC-R5.6** Given a `deck_size` > 1 registration with fewer than `deck_size` beys, when admin attempts confirm, then API returns `422` (`ErrBeyCountMismatch`) and status stays unchanged until the deck is full.
- **AC-R5.7** Given a proof code, when an admin resolves it (case and surrounding spaces forgiven), then the same registration detail the review queue serves is returned; an unknown code returns `404`, and a non-admin `403`.

### R6 Challonge add & auto-create
- R6.1 After `confirmed`, the system adds the participant to the event's **Stage 1 (Round Robin)** bracket by email + username; stores Challonge participant id → `added_to_bracket`.
- R6.2 If the event has no Stage 1 bracket yet, the system **auto-creates it** (Challonge v2.1, round robin, closed public registration) at first add.
- R6.3 Challonge errors surface clearly; state stays retryable.
- R6.4 Stage 2 (Double Elimination) support: admin may link/create the Stage 2 bracket once Stage 1 is complete; app can seed from RR standing (see §9.1 and §11).
- R6.5 From an **event card**, the admin can run one idempotent action that **creates the Stage 1 bracket when the event has none** and then **adds every `confirmed` participant** to it — never unconfirmed ones, and never twice (`added_to_bracket` ones are skipped). Response summarises the sync: bracket link, added / already-added / not-confirmed counts, and any per-registration failures (which stay retryable).
- R6.6 From an **event card**, any signed-in user can **view all matches** played on the event's bracket — every round of the Stage 1 group stage and the Stage 2 double-elimination top cut — fully paginated from Challonge (so none are silently dropped), resolved with the players' names, scores and winner, and grouped by stage.
- **AC-R6.1** Given a `confirmed` registration for an event with an existing Stage 1 link, when admin adds to bracket, then Challonge participant created, id stored, status → `added_to_bracket`.
- **AC-R6.2** Given a `confirmed` registration for an event without a Stage 1 bracket, when admin adds to bracket, then a new round-robin Challonge tournament is auto-created, linked, and the participant added.
- **AC-R6.3** Given Challonge unreachable/erroring, when admin adds to bracket, then API returns a clear error and registration remains `confirmed` (retryable).
- **AC-R6.4** Given a Stage 1 bracket completes with standings, when admin creates Stage 2, then upper/lower-half seeding guidance is provided and participants can be added to Stage 2.
- **AC-R6.5** Given an event card for an event whose bracket already exists and has `confirmed` participants, when admin runs the sync action, then every un-bracketed `confirmed` participant is added once and the response reports added / already-added / not-confirmed counts.
- **AC-R6.6** Given a signed-in user opens an event that has a linked bracket, when they request "view all matches", then the API returns **every** match on the bracket (both stages, paged until exhausted) with each side resolved to a player name, its scores, stage label and winner.
- **AC-R6.7** Given an event with no bracket, or Challonge unreachable, when a user requests matches, then the API returns an empty match list / a clear `502` respectively — never a partial list.

### R7 Parts catalog (admin)
- R7.1 Admin can list/import/add/disable **Blades**, **Ratchets**, **Bits**.
- R7.2 Seed data for Beyblade X shipped with the app (initial set, extendable).
- **AC-R7.1** Given admin, when they add a Blade/Ratchet/Bit entry, then it is queryable and selectable in R4 forms.
- **AC-R7.2** Given a disabled part used in a bey submission, then API returns `422`.

---

## 8. Phase 2 — Rating System (design summary; detailed AC added at Phase 2 start)

### 8.1 Sync (admin-triggered)
- Admin presses **Sync** on a `completed` rated event → fetch matches from **all linked brackets** (Stage 1 RR + Stage 2 DE) → upsert by Challonge match id → apply completed matches → update ratings **immediately**.
- **Recompute:** if a result is edited on Challonge, admin may trigger a full chronological recompute across the season's rated events from stored results.

### 8.2 Rating rules (season-only, compressed)
- **Start of season:** every player's rating resets to **1200**. Ratings do not carry across seasons and there is **no career rating**.
- Expected score: `E = 1 / (1 + 10^((R_opp − R)/250))` — a **compressed curve** (smaller than chess's 400) so strong players cannot stretch far from 1200.
- Actual score `S` = 1 (win), 0.5 (draw), 0 (loss). `Δ = K·(S − E)`.
- `K = 40` for the player's **first 5 rated matches of the season** (calibration, hidden from leaderboard), then `K = 24`.
- One Challonge match = one rated game (Stage 1 and Stage 2 both count).
- **Guardrails:** ratings are bounded to **[1000, 1400]**. A result that would push a player past a bound is clipped at the bound; deltas are computed so the match stays fair (spec exact clipping algorithm in Phase 2 AC/tests).

Worked examples (after calibration, K = 24):
| Match | E (winner) | Winner Δ | Loser Δ |
|---|---|---|---|
| 1200 vs 1200 | 0.50 | +12 | −12 |
| 1350 vs 1200 | 0.80 | +5 | −5 |
| 1200 beats 1350 (upset) | 0.20 | +19 | −19 |
| 1200 vs 1000 (at floor) | 0.86 | +3 | −3 |
| 1000 beats 1200 (upset) | 0.14 | +21 | −21 |

Effect: with divisor 250 most players settle within roughly ±150–200 of 1200; floor 1000 and cap 1400 guarantee no 900 or 1600 ratings; every season starts everyone equal at 1200, so nobody is ever "too far behind" to catch up.

### 8.3 Seasons & leaderboard
- **A season leaderboard** lists only players with **≥5 rated matches in that season**, sorted by current season rating. Fewer than 5 → hidden (calibrating / not yet ranked).
- Rating **resets to 1200** at the start of each new season.
- **Profile:** shows the player's current season rating and W/L, and **per-season history** entries (e.g., `Season 2026-1 · 1345 · 12W-4L`) for past seasons they were ranked in.
- Players with <5 matches show "calibrating" instead of a rank.

---

## 9. Third-party integrations & deferred items

### 9.1 Challonge (v2 REST)
- Event may map to **up to two Challonge tournaments** (Stage 1 RR, Stage 2 DE); both stored on the event.
- Used for: auto-create Stage 1; add participant (email + username); create/link Stage 2 and read RR standings for seeding; fetch completed matches from both brackets for sync.
- **Caveat (open):** Challonge does not natively seed participants directly into a double-elimination losers bracket. Exact Stage 2 mechanics (two tournaments, manual seeding, or a supported workaround) are resolved during Challonge integration. Ratings only need final match results, so this does not block Phase 1.

### 9.2 WhatsApp (Phase 1 record forward)
- Verified **deck photo** forwarded on confirm to a configured WhatsApp recipient.
- **Adapter-based:** mock in dev/test; real impl can be WhatsApp Business/Cloud API or another working solution (any accepted). Needs credentials later; failures never block confirmation.
- Open: exact recipient/number, template copy, consent expectations.

### 9.3 Deferred (Phase 3) — not designed yet
- **QRIS payments** — replaces manual mark-paid with a PSP webhook integration (needs merchant account).
- **AI part recognition** — uses the stored deck photos + catalog to auto-suggest Blade/Ratchet/Bit.

---

## 10. Architecture

```
[Next.js responsive SPA] ─HTTPS/JSON→ [Go REST API] → [PostgreSQL]
      (Android/PC/tablet)                  │
                                           ├→ [Challonge REST v2] (stages 1–2)
                                           └→ [WhatsApp adapter (mock → real)]
```

- Go: REST + JWT (Google OAuth + email/password), domain services (registration, check-in, Challonge client, Elo engine Phase 2, WhatsApp adapter), Postgres.
- Next.js: auth, events, profile/proof, admin flows, leaderboards.
- CI/CD → Azure (build, test, deploy; free tier).

---

## 11. Open Questions / Assumptions

1. [open] Challonge Stage 2 mechanics (§9.1): how the "lower half into losers bracket" double-elimination is represented (likely two tournaments; seeding may be manual in Challonge).
2. [assumed] Season boundaries: admin-created seasons; exact cadence (4–6 months) set by admins.
3. [open] WhatsApp: recipient/number; adapter solution chosen when credentials exist.
4. [open] Guardrail bounds [1000, 1400] and divisor 250 — confirm or adjust; these are constants in the Elo engine.
5. [assumed] Admin confirm happens on-site (bey physically present).
6. [open] Beyblade X catalog seed list — start from the current X legal/standard list.
7. [assumed] A player calibrates per season (first 5 matches of each season use K=40 and are hidden from the board).
8. [assumed] Events without `is_rated` produce no rating changes; only synced completed matches count.
