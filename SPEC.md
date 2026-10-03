# Beytenzorg — specification

> One spec, one file. Supersedes the old two-document split (`SPEC.md` +
> `SPEC.v2.md`); those are in git history.
> Status: **living document**. Development is spec-driven: every requirement
> `R*` has acceptance criteria `AC-*`, and tests are written before implementation.
> Decisions accumulate in the [decision log](#11-decision-log) as `D#`.

---

## 1. Purpose

A **leaderboard-first** web app for the Beytenzorg Beyblade X community.

1. The **public homepage is the season leaderboard** — Rank Points, percentile
   bands, top 10 highlighted. No login required.
2. Everything else (registration, deck check-in, match history, admin) needs an account.
3. On tournament day the app replaces the paper flow: register on your phone, set
   your deck and upload one deck photo, then show your QR at the desk — the admin
   scans it and that registration opens with the deck photo and declared parts, so
   they can check the beys against the photo, take payment, and add the player to
   the Challonge bracket without hunting the queue.

---

## 2. Actors & Roles

| Role | Can do |
|---|---|
| **Participant** | Register/login (unique username); register for an open event; set the deck (parts) and upload one deck photo; see the desk QR once the deck is submitted; view the leaderboard, own RP and match history. |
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
- **Format (G)** — the event rule for how many beys each player registers (`1G`/`3G`/`4G`/`5G`), stored as the event's `deck_size`.
- **Calibration** — a player's RP is hidden until they have played **≥8 rated matches** (one tournament). There is **no separate leaderboard window**: bands render from the first calibrated player (D24).
- **Band** — the percentile group a calibrated player sits in: **Top 20%**, **Top 60%**, then **Participant** (the remainder, with no award).
- **Guest** — a Challonge participant with **no account linked to it**, i.e. no registration carrying its Challonge participant id (D34/D37 — never matched by name). Anchored at base RP, never tracked, never calibrated, never on the leaderboard — but their opponent still moves.
- **Proof code** — the unique showable code on a registration whose deck is submitted; the QR encodes a link carrying it (D39). It is surfaced from **deck submission**, not from acceptance (D47).

---

## 4. Tournament-day flow (core loop)

1. **Admin opens registration** for the day's event.
2. **Participant one-click registers** (account required).
3. **Participant sets the deck** — exactly `deck_size` beys (parts) **and** uploads **one photo of the whole deck**. Submitting the deck is what puts the desk QR on their card.
4. **The participant shows the QR**, the **admin scans it** → the **desk page** opens on that registration with its deck photo and declared parts (D39/D48). Working the queue and typing the code still work; the scan just skips the search.
5. **At the desk** the admin checks the physical beys against the photo and collects payment (cash or transfer — recorded by hand; there is no payment integration, D28).
6. If both are fine, the admin **accepts** in the web — one action that records *paid* + *deck verified* — and **adds them to the Challonge bracket**.

Rules:
- The QR is available from **deck submission** (`submitted`), so the desk check uses
  it; it does not wait for the admin to accept (D47).
- A scan opens a **page of its own** (`/scan?code=…`), not the app with the review
  panel below the admin sections: at the desk the registration is the only thing
  that matters, and on a phone nothing should sit between the admin and the player
  (D48). On a narrow screen the registration renders *before* the queue.
- No payment integration: *mark paid* is a manual admin button.
- A deck stays editable until the bracket starts; the "deck lock" (D27) was
  dropped before it was built — see the decision log.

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
- Only **completed matches on rated events** count. Challonge stays the bracket tool and the source of match results; sync is **admin-triggered**. Every event managed in the app is rated (D36).

---

## 7. Calibration

- **Player:** RP is hidden until **≥8 rated matches** — i.e. after one tournament. This is exactly the window the K ramp spans.
- **Leaderboard:** no event threshold — a band renders as soon as one player is calibrated, and a late joiner lands wherever their RP sorts them, not at the bottom by default.
- The player window resets at the start of each season.

---

## 8. Functional requirements & acceptance criteria

Tests are written against these IDs (R = requirement, AC = acceptance criterion).

### R1 Auth & accounts
- R1.1 Email+password signup/login and Google SSO; JWT session from Go.
- R1.2 Signup collects a **unique username**.
- R1.3 First-account-as-admin bootstrap (while no admin exists).
- R1.6 An existing **admin grants or revokes the admin role in-app**; the **last remaining admin cannot be demoted** (D38).
- R1.7 **Password recovery without email** (D43): a signed-out user **requests** a reset (the answer never reveals whether the email is registered); an **admin issues a one-time temporary password** (shown once, and clearing the request); a signed-in user **changes their own password**, which is how a temp password is replaced.
- **AC-R1.1** Given no session, when a user registers with email+password and username, then an account + valid session are returned and the username is reserved.
- **AC-R1.2** Given an unauthenticated user, when they log in via Google, then an account is created or linked and a session is returned.
- **AC-R1.3** Given a protected endpoint, when no/invalid token is sent, then API returns `401`.
- **AC-R1.4** Given two users, when the second tries to register an already-taken username, then API returns `409`.
- **AC-R1.5** Given a fresh deployment with zero admins, when the first user registers, then that user has role `admin`.
- **AC-R1.6** Given an admin, when they promote a participant, then the role is persisted, the account list shows it, and the promoted user is an admin on their next sign-in (the role rides in the token); given a participant, when they call the user-admin endpoints, then API returns `403`; given the last admin, when they demote themselves, then API returns `409`.
- **AC-R1.7** Given a signed-out user, when they request a reset, then the response is identical whether or not the email exists, and an existing account is flagged in the admin user list; given an admin, when they issue a reset, then a temporary password is returned exactly once, the flag clears, and that password signs in; given a signed-in user, when they change their password, then a wrong current password is `403`, a too-short new one is `422`, and afterwards only the new password works.

### R2 Seasons & events
- R2.1 Admin creates a **season** (name, start/end). Events belong to exactly one season.
- R2.2 Admin creates an event: season, name, date, location/notes, **price (IDR)**, status (`draft|open|closed|completed`), **format (`deck_size`, default 1G)**, optional Challonge link. Every event is rated (D36).
- R2.3 Public event list shows open/closed events of the current season.
- **AC-R2.1** Given an admin, when they create a season and an event (price set, Challonge link optional), then the event appears publicly once `open`.
- **AC-R2.2** Given a non-admin, when they call create/update season or event, then API returns `403`.
- **AC-R2.3** Given a draft event, when a participant tries to register, then API rejects with reason.

### R3 Registration + proof code
- R3.1 Logged-in participant registers for an `open` event once.
- R3.2 A unique **proof code** is generated at registration; **surfaced from deck submission** (`submitted`) so it is available at the desk before the admin accepts (D47).
- **AC-R3.1** Given an open event, when a participant registers, then a `registered` registration with a unique code is created.
- **AC-R3.2** Given a second registration for the same event+user, then API returns `409`.
- **AC-R3.3** Given a registration still `registered` (no deck submitted yet) or `cancelled`, when the participant fetches their proof code, then it is not returned.
- **AC-R3.4** Given a `submitted`, `confirmed` or `added_to_bracket` registration, when the participant fetches their profile, then the proof code/QR is returned.

### R4 Deck submission (participant)
- R4.1 Participant declares, per registration, exactly the event's **`deck_size` beys**; each bey = **parts only** (Blade + Ratchet + Bit from catalog). The whole deck is **photographed once** as a single image uploaded separately (D18). Status → `submitted` on the first bey or the deck photo.
- R4.2 Deck-photo upload validated (image type/size); every bey's parts validated against the catalog.
- R4.3 The deck form is **all-at-once, not one bey at a time**: a registration missing *k* beys renders *k* bey rows together, so a 3G deck shows all three slots in one pass. Each row is one bey in any of the shapes R4.5 allows; a row that is partly filled blocks submission with a named error rather than being silently dropped, and one submit posts every complete row.
- R4.4 Part inputs are **searchable and sorted A→Z**. The catalog is large enough that a native `<select>` is unusable on a phone, so each part field is a filtered text input backed by the catalog names (R7.1).
- R4.5 A bey is one of three shapes (D49). **Basic/Unique:** Blade + Ratchet + Bit. **CX:** Chip + Main or Metal Blade + Assist Blade + Ratchet + Bit. **Ratchet-integrated:** a Ratchet-Integrated Blade + Bit, with no ratchet at all. In the deck form the **blade is chosen first and decides the shape** — that ordering is what makes both directions of the Expand rule hold on their own: a plain CX blade renders the over-blade slot **locked**, and the over-blade slot does not appear at all until an Expand (Metal) blade is chosen, so an Over Blade can never be paired with a non-Expand blade. Two hand-known restrictions ride on top: **ClockMirage takes only a Simple Type Ratchet** (the "RBT" joint — D52), and a ratchet-integrated blade rejects a separate ratchet. A **Ratchet-Integrated Bit** (`Turbo`, `Operate`) is the mirror case: it is a bit that brings its own ratchet, so it is offered in **both** the Ratchet and the Bit list, and the two fields are **paired** — picking it in either fills the other, and changing either one back clears the pair. The form checks each rule for an immediate message and the API re-checks it, because the admin can record parts from their own device too.
- **AC-R4.1** Given a `registered` registration, when the participant declares valid parts for ≥1 bey and uploads a valid deck photo, then status becomes `submitted` and beys + photo are stored.
- **AC-R4.2** Given an unknown catalog part id, or a non-image/oversized deck-photo upload, then API returns `422` and status is unchanged.
- **AC-R4.3** Given a `deck_size` > 1 (e.g. 3G) registration, when the participant tries to declare more than `deck_size` beys, then API returns `422` (`ErrDeckFull`) and no extra bey is stored.
- **AC-R4.4** Given a 3G registration with 0 beys declared, when the participant opens the deck card, then three bey rows are shown at once; given 1 bey already declared, then two rows are shown.
- **AC-R4.5** Given a row with only some of the parts its line asks for chosen, when the participant submits, then the form reports which bey is half filled in and posts nothing.
- **AC-R4.6** Given `BahamutBlitz BK1-50I` (chip Bahamut, Metal blade Blitz, Over blade Break, Assist Knuckle, ratchet 1-50, bit Ignition), when declared, then it is stored and returned with all six parts. Given an Over Blade on a non-Expand main blade, then `422` (`ErrOverBladeNeedsExpand`). Given a ratchet-integrated blade with a separate ratchet, or a CX blade without a chip/assist, then `422` (`ErrBeyComposition`).
- R4.10 A deck's parts are **all different**: a 3on3 deck is "three Beyblades with different parts", so no catalog part may appear in two beys of the same registration (D51). The rule spans the whole deck — every slot of every bey (blade, chip, over blade, assist blade, ratchet, bit) — and a ratchet-integrated bit counts once even though it fills two slots. Both the deck form (the pickers hide parts the deck already uses) and the API enforce it; the API error names the repeated part.
- **AC-R4.7** Given `ClockMirage` with a standard `9-60` ratchet, then `422` (`ErrRatchetRestricted`); with any Simple Type Ratchet (`9-65`, `3-85`, `4-55`, `7-55`, `M-85`), then it is stored. A ratchet-integrated bit (which brings a standard ratchet) is also refused.
- **AC-R4.8** Given a Ratchet-Integrated Bit (`Turbo`/`Operate`) chosen in the deck form's Ratchet or Bit field, then the other field is filled with the same part; changing either field clears the other. On submit, `PegasusBlast ATr` (chip Pegasus, main blade Blast, assist Assault, bit Turbo) is stored with `ratchet_id` empty; supplying a *different* ratchet alongside the ratchet-bit is rejected with `422` (`ErrBeyComposition`).
- **AC-R4.9** Given an admin opening "record a bey's parts myself" (R5.2), then the form offers the same pickers as the participant deck form — blade/main blade, chip, over blade, assist blade, ratchet and bit — so the admin can hand-enter a CX or ratchet-integrated bey, not only Basic.
- **AC-R4.10** Given a 3G registration whose first bey uses `DranSword`, when the participant declares a second bey that also uses `DranSword`, then API returns `422` (`ErrPartRepeated`, naming `DranSword`) and no bey is stored; a second bey with entirely different parts is accepted. Given an admin *editing* an existing bey without changing its parts, then it is not treated as colliding with itself.

### R5 Admin confirmation (paid + verify), incl. WhatsApp
- R5.1 Admin views a registration's submitted bey parts and its single deck photo on their device.
- R5.2 Admin actions: **confirm** (paid + verified), **request retake** (→ `submitted` + note), **record/correct a bey's parts** and **capture the deck photo** themselves, then confirm.
- R5.3 Confirmation requires the **full deck** (`deck_size` beys' parts declared/verified) **and a deck photo present** (D18) — a 3G event cannot be confirmed with 1–2 beys.
- R5.4 On confirm, forward the single deck photo to the configured WhatsApp record (mock in dev/test; deferred in production — D31).
- R5.5 The admin resolves a participant's **proof code** — scanned from their QR or typed — straight to that registration, instead of matching a username by eye in the queue (D39). This is how the desk check starts: the code is on the participant's card from deck submission (D47), and a scan opens the **desk page** (`/scan?code=…`) with the registration and nothing above it (D48).
- **AC-R5.1** Given a registration in `submitted` with a full deck + deck photo, when admin confirms, then status → `confirmed` (its proof code is already visible from submission — D47).
- **AC-R5.2** Given a registration with no deck photo — or no beys at all — when admin attempts confirm, then API returns `422` and status is unchanged.
- **AC-R5.3** Given admin "request retake", then status reverts to `submitted` with the admin's note attached (asking for a clearer deck photo).
- **AC-R5.4** Given a successful confirm, when the WhatsApp adapter is enabled, then a send is recorded (deck photo, username, event, parts); failures log and do not block confirmation.
- **AC-R5.5** Given a non-admin, when they call confirm/retake/capture, then API returns `403`.
- **AC-R5.6** Given a `deck_size` > 1 registration with fewer than `deck_size` beys, when admin attempts confirm, then API returns `422` (`ErrBeyCountMismatch`) and status stays unchanged until the deck is full.
- **AC-R5.7** Given a proof code, when an admin resolves it (case and surrounding spaces forgiven), then the same registration detail the review queue serves is returned; an unknown code returns `404`, and a non-admin `403`.

### R6 Challonge add & bracket
- R6.1 After `confirmed`, the system adds the participant to the event's **Challonge bracket** by name; stores the Challonge participant id → `added_to_bracket`.
- R6.2 If the event has no bracket yet, the system **auto-creates it** (Challonge v2.1) at first add.
- R6.3 Challonge errors surface clearly; state stays retryable.
- R6.5 From an **event card**, the admin can run one idempotent action that **creates the bracket when the event has none** and then **adds every `confirmed` participant** to it — never unconfirmed ones, and never twice (`added_to_bracket` ones are skipped). Response summarises the sync: bracket link, added / already-added / not-confirmed counts, and any per-registration failures (which stay retryable).
- R6.6 From an **event card**, any **signed-in** user can **view all matches** played on the event's bracket — every round of the group stage and the double-elimination top cut — fully paginated from Challonge (so none are silently dropped), resolved with the players' names, scores and winner, and grouped by stage. Match history is login-only (D40); the *results* are public, the endpoint is not.
- **AC-R6.1** Given a `confirmed` registration for an event with an existing bracket link, when admin adds to bracket, then a Challonge participant is created, id stored, status → `added_to_bracket`.
- **AC-R6.2** Given a `confirmed` registration for an event without a bracket, when admin adds to bracket, then a new Challonge tournament is auto-created, linked, and the participant added.
- **AC-R6.3** Given Challonge unreachable/erroring, when admin adds to bracket, then API returns a clear error and registration remains `confirmed` (retryable).
- **AC-R6.5** Given an event card for an event whose bracket already exists and has `confirmed` participants, when admin runs the sync action, then every un-bracketed `confirmed` participant is added once and the response reports added / already-added / not-confirmed counts.
- **AC-R6.6** Given a signed-in user opens an event that has a linked bracket, when they request "view all matches", then the API returns **every** match on the bracket (both stages, paged until exhausted) with each side resolved to a player name, its scores, stage label and winner.
- **AC-R6.7** Given an event with no bracket, or Challonge unreachable, when a user requests matches, then the API returns an empty match list / a clear `502` respectively — never a partial list.

*(The old R6.4 "create/seed a separate Stage 2" is superseded: the auto-created bracket is already the two-stage format (groups → double elim), so there is no separate second tournament to seed.)*

### R7 Parts catalog (admin)
- R7.1 Admin can list/import/add/disable every part slot: **Blades**, **Ratchets**, **Bits** (Basic/Unique Line) and the Custom Line parts — **Lock Chips**, **Main Blades**, **Metal Blades**, **Over Blades**, **Assist Blades**, **Ratchet-Integrated Blades** and **Ratchet-Integrated Bits** (D49).
- R7.2 Seed data for Beyblade X shipped with the app (initial set, extendable): **95 blades, 37 ratchets, 52 bits, 28 lock chips, 16 main blades, 6 metal blades, 6 over blades, 19 assist blades, 6 ratchet-integrated blades, 2 ratchet-integrated bits** (`Turbo`, `Operate`), scraped from the wiki's *Takara Tomy* release lists — Hasbro-only parts and non-X (Burst) parts excluded, names in their Takara Tomy spelling.
- R7.3 Bits carry their **product-code abbreviation** (Flat is `F`, Low Orb is `LO`) so parts can be shown the way boxes and players write them.
- R7.4 A catalog that predates the Takara Tomy scrape is **reconciled on boot**: the eight English blade names the first seed shipped (e.g. `Dagger Dran`) are **disabled**, so the picker does not show both `Dagger Dran` and `DranDagger` (D50). Retiring is non-destructive — the row is kept and only turned off, so a bey already declared against it still resolves — and idempotent, so it is safe at every boot.
- **AC-R7.1** Given admin, when they add a Blade/Ratchet/Bit entry, then it is queryable and selectable in R4 forms.
- **AC-R7.2** Given a disabled part used in a bey submission, then API returns `422`.
- **AC-R7.3** Given the seeded catalog, when it is regenerated, then every part slot is still populated and the parts behind the D49 CX rules (Bahamut, Blitz, Break, Knuckle, ClockMirage, GloryValkyrie, Turbo, Operate) are present.
- **AC-R7.4** Given a database that already holds the legacy blade `Dagger Dran`, when the app boots, then `Dagger Dran` is disabled (absent from the public catalog) while the scraped `DranDagger` stays enabled; running the reconciliation again changes nothing.

### R8 Rank Points engine (`internal/rating`)
The engine is a **pure function** over one player's season state: no storage, no network, no clock.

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

### R9 Standings & leaderboard (`internal/standings`)
The service folds results into season ratings and serves the public board. The store gains `GetPlayerRating`, `ListSeasonRatings`, `RecordMatch`, `GetMatchByExternalID` and `ListMatchesBySeason`; the HTTP surface is `GET /api/leaderboard`.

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

### R10 Challonge result sync (`internal/ratingsync`)
Challonge stays the bracket tool and the source of match results (D4); the sync is **admin-triggered**. The service reads the event's already-resolved match list (R6.6), links each participant back to an account through the registration the QR add wrote (`ChallongeParticipantID`, R6), and feeds each finished match to `standings.ApplyResult`. HTTP surface: `POST /api/admin/events/{id}/sync-ratings`.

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

## 9. Integrations & deferred items

### 9.1 Challonge (v2.1, JSON:API)
- The event maps to **one Challonge tournament** in the two-stage format (round-robin groups → double-elimination top cut), stored on the event.
- Used for: auto-create; add participant (name only); read the match list (both stages) for "view all matches" and for the result sync.
- Authenticated as the account owner with `CHALLONGE_API_KEY` via the documented headers (`Authorization-Type: v1` + `Authorization: <key>`); auto-created brackets omit `url` so Challonge generates a unique slug (D19).

### 9.2 WhatsApp (record forward)
- Verified **deck photo** forwarded on confirm to a configured WhatsApp recipient.
- **Adapter-based:** mock in dev/test; the real implementation is **deferred** (D31). Failures never block confirmation.

### 9.3 Deferred (backlog) — not designed yet
- **QRIS payments** — replaces manual mark-paid with a PSP webhook (needs a merchant account).
- **AI part recognition** — uses stored deck photos + catalog to auto-suggest Blade/Ratchet/Bit.
- **WhatsApp forward**, **caste/guard/challenge matches**, **tournament summary**, **deck lock**.
- **Email-based self-service password reset** (would replace D43's admin hand-off). Prerequisite is a **domain we own** — a provider (e.g. Resend/Brevo) can only deliver to arbitrary inboxes from a domain with SPF/DKIM/DMARC records, and `*.vercel.app` is not one. The code is small (a `Mailer` adapter behind the existing request flow, plus a hashed, expiring, single-use token); the admin path stays as the fallback. Deferred until the domain exists.

---

## 10. Architecture

```
[Next.js responsive SPA] ─HTTPS/JSON→ [Go REST API] → [PostgreSQL]
      (Android/PC/tablet)                  │
                                           ├→ [Challonge API v2.1]
                                           └→ [WhatsApp adapter (mock → real)]
```

- Go: REST + JWT (Google OAuth + email/password), domain services (auth, events, registration, check-in, Challonge client, rating engine, standings, ratingsync), Postgres (with an in-memory store for tests).
- Next.js: auth, events, profile/proof, admin flows, leaderboards, and the desk-scan page (`/scan`).
- Deploy: Vercel (frontend) + Northflank (Go API) + Neon (Postgres). Both auto-deploy on push to `main`.

---

## 11. Decision log

**Carried forward (still in force):** D1 (Next.js frontend), D2 (Go + Postgres), D4 (Challonge stays the bracket tool), D5 (event creation), D6 (photo-first check-in), D7 (accept is one admin action covering *paid* + *verified* — the code keeps a single `confirm`, no separate flags), D11 (Beyblade X parts model, unique username), D17 (G-count `deck_size`), D18 (one deck photo per registration), D19 (Challonge v2.1 via `CHALLONGE_API_KEY`).

**Superseded:** D3 (Azure → the free-tier stack: Vercel + Northflank + Neon), D8 (WhatsApp forward — deferred, D31), D13 (naming → **RP**), D14 (≥5 matches → 8-game calibration + percentile bands), D15 (two-stage bracket detail — the auto-created bracket is the two-stage format), D16 (no QRIS integration; manual mark-paid), D27 (deck lock — **dropped**, see below).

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
| D28 | No payment integration. "Mark paid" is a manual admin button; the Challonge add requires the registration to be accepted. |
| D29 | The **combo list** feature is dropped; a post-tournament **summary** (including decks) is backlog. |
| D30 | The **caste/guard/border-challenge** system is **deferred** to backlog. For now, bands are computed from RP alone — no challenges. |
| D31 | Deferred to backlog: QRIS, AI part recognition, WhatsApp forward, guard/challenge matches. |
| D32 | **Progressive K:** K ramps **40 → 24** across the 8-game calibration window, then holds at 24 — replacing the 40-then-24 step. Calibration never exceeds 10 games. |
| D33 | **RP constants:** divisor **400** (standard curve), base **1200**, **floor 1000**, **no ceiling** — the season reset is the anti-runaway mechanism, not a cap. |
| D34 | **Guests.** A Challonge participant with **no account linked** (nothing carries its Challonge participant id — never a name match, D37) is anchored at base **1200**: never tracked, never calibrated, never on the leaderboard — but the tracked opponent's result is still scored against 1200, and those games count toward the opponent's calibration. |
| D35 | The unawarded third band is labelled **Participant** and carries `awarded: false`, so the leaderboard always renders as three sections. |
| D36 | **Every event managed in the app is rated.** `is_rated` defaults to **true** and is no longer an admin choice. The field and column stay; no code enforces the flag. Test events go in a throwaway season instead. |
| D37 | **Results sync is admin-triggered and idempotent, keyed on the Challonge match id.** A bracket participant links to an account only through the `ChallongeParticipantID` the QR add writes — there is no name matching, so a hand-added participant is a guest (D34) rather than a guess that could double-count a registered account. |
| D38 | **An existing admin grants the admin role in-app** (`GET /api/admin/users`, `PATCH /api/admin/users/{id}`), replacing the `ADMIN_EMAILS` allowlist this spec used to propose. Two guards: the **last admin cannot be demoted**, and the role is only re-read from the token, so a promoted user signs in again. |
| D39 | **The desk QR is a link, not a scanner.** The participant's QR encodes `…/scan?code=<proof code>`; the admin's own camera app opens it and the desk page resolves the code to that registration (R5.5/D48). No camera library, no permission prompt, no in-app scanner — and the proof code stays a readable identifier, because the admin can still type it or work the queue by hand. The code is not a secret for the same reason: the only action it leads to is admin-gated and already idempotent. |
| D40 | **Match history is login-only.** `GET /api/events/{id}/matches` requires an account (R6.6); the *results* are public, the endpoint is not. |
| D41 | **The deck lock (D27) is dropped.** A deck stays editable until the bracket starts; no re-scan flag and no photo-only window is built. The complexity was never justified at this scale — the admin sees each deck at the desk anyway. |
| D42 | **Brand = the club's own brand sheet.** Palette black `#000000`, lime `#bdd631`, green `#8ac541`, white `#ffffff`; the circular BTZ badge is the logo and app icon. Lives in `frontend/app/globals.css` tokens + `frontend/public/btz-badge*.png`. |
| D44 | **Email-based self-service reset is deferred, not rejected.** D43's admin-mediated flow stands. The blocker is not code but a **domain we own**: providers only deliver to arbitrary inboxes from a domain with SPF/DKIM/DMARC, and the app lives on `*.vercel.app`. When a domain exists, the change is a `Mailer` adapter behind the existing non-enumerating request endpoint (a hashed, expiring, single-use token in the link), with the admin hand-off kept as the fallback. |
| D45 | **The UI is a class-based design system, not inline styles.** Colour, shape, depth and motion live in `frontend/app/globals.css` as tokens + component classes; components carry layout inline only. Inline styles cannot express `:hover`, `:focus-visible`, transitions or keyframes — which is what made the first pass read as stiff — so every interactive state is now CSS. The two duplicated style maps (`styles` in `page.tsx`, `s` in `bey.tsx`) are gone, the dead `page.module.css` boilerplate is deleted, and the stale indigo focus/selection rings are re-themed to lime. |
| D46 | **The desk scan is optimised for latency, not just correctness.** Opening a scanned registration used to cost up to **15 sequential Postgres round trips**: the proof lookup returned a row that `AdminDetail` then re-fetched, and part names cost one `GetPart` **per part** (nine for a 3G deck). Now the proof lookup hands its row straight to the detail builder, the four side loads (event, beys, deck photo, catalog) run **concurrently**, and names come from **one** catalog read indexed by id — two waves instead of fifteen. On the client the lookup is kicked off by an inline script in `app/layout.tsx` while the HTML is still parsing, so the request overlaps the bundle download and hydration instead of following them, and `components/bey.tsx` (which carries the QR renderer) is split out of the first-load bundle. The scan state is read via `useSyncExternalStore` so the hydration render matches the server instead of mismatching and forcing a client re-render. |
| D47 | **The proof code is surfaced from deck submission, not from acceptance.** The desk flow needed the QR *before* the admin accepts — the scan is how the admin pulls up the deck photo and declared parts to check them and to take payment — but the code was gated on `confirmed`, so at the one moment it was needed there was nothing to scan and the admin had to hunt the username in the queue. The gate is now the deck, not the acceptance: `registered` and `cancelled` hide the code, `submitted`/`confirmed`/`added_to_bracket` show it. Nothing about D39 changes — the code is still not a secret, because the only action behind it is admin-gated and idempotent. |
| D48 | **A scan opens a page of its own: `/scan?code=…`, not the app.** Opening the scanned registration inside the home page put it under the Admin tab's season/event panel, so the admin had to scroll to reach the person standing in front of them — and on a phone the review grid stacked the *queue* above the registration, so the scroll was still there even after opening it. The desk page carries only the review, and below 880px the registration renders **before** the queue (`order: -1`). Signed out, it hands off to the home page's sign-in screen and then forwards the code straight back, so the admin never rescans; the older `?scan=` form still works and is forwarded too. The layout's inline prefetch now keys off either form, so the lookup still overlaps the bundle download. |
| D49 | **The seeded catalog is scraped from the wiki's Takara Tomy lists, and the Custom Line is a first-class composition.** The old seed was eight blades and eight bits — a token set, not the game. It is replaced with every Takara Tomy part (**R7.2**), pulled from `List_of_Beyblade_X_products_(Takara_Tomy)` plus the part category pages, keeping the Takara Tomy name (`DranSword`, not `Sword Dran`), dropping Hasbro-only releases (`AFC`/`NFC` chips, the `I` Over Blade) and the non-X Burst parts that share the `Blades` category. Bits keep their product-code abbreviation (**R7.3**). The Custom Line gets its own slots instead of being shoehorned into Blade + Ratchet + Bit: a CX bey is **Chip + Main Blade + Assist Blade**, plus an **Over Blade** only when the main blade is a **Metal Blade** (the Expand Blade), and a **Ratchet-Integrated Blade** replaces blade *and* ratchet. Two wiki fields drive this directly — `System2=Expand Blade` and `RatchetBlade`. A **Ratchet-Integrated Bit** (`Turbo`, `Operate`, from `Category:Ratchet-Integrated Bits`) is the mirror case and replaces ratchet *and* bit: it is offered in both pickers, and the form pairs the two fields (choosing it in either fills the other; changing either clears the pair), while the API accepts it in the bit slot with no `RatchetID` or with the same part repeated. Both forms reach every shape — the admin's record form shares the participant form's pickers (D49; **AC-R4.9**). The only hand-encoded rule is **ClockMirage's ratchet restriction** — the wiki records the ratchet *class* (`Category:RBT-Ratchets`) but not which blades require one (D52). |
| D50 | **A rename in the catalog is a new part, so the old name is retired rather than left behind.** The first seed shipped eight blades under their English spellings (`Dagger Dran`, `Wizard Arrow`, …); the Takara Tomy scrape renamed all eight (`DranDagger`, `WizardArrow`, …). `Seed` is additive — it inserts by type+name and never deletes or renames, on purpose, so it can never clobber an admin's work — which means a database seeded before the scrape ends up holding **both** rows, and the blade picker shows `Dagger Dran` *and* `DranDagger` side by side. Rather than weaken `Seed` into an overwriter, a separate idempotent step (**R7.4**) **disables** exactly the eight known legacy names at boot: the row survives so beys already declared against it still resolve, it just stops being offered. Handled by name, not by diffing the whole catalog, so an admin-created or admin-renamed part is never touched. |
| D51 | **A part may not appear twice in a deck.** The wiki's Glossary defines a 3on3 battle as "three Beyblades with **different parts**", and the BX-08 3on3 Deck Set ships three beys that share none (HellsScythe 3-80B, WizardArrow 4-60N, KnightShield 4-80T) — so the deck, not the single bey, is the unit of uniqueness. Enforced across every slot of every bey in a registration (`ErrPartRepeated`, **AC-R4.10**); a ratchet-integrated bit counts as one part so filling both its slots never self-collides, and the admin's edit path skips the bey being edited so re-saving it is not a collision with itself. The form hides parts the deck already uses, so the rule is rarely hit by typing; the API is the authority. |
| D52 | **"Simple Type Ratchet" is a joint class, not a suffix.** The request called ClockMirage's ratchets "X-X5, not X-X0"; the wiki names the actual thing — the **Simple Type Ratchet** (Hasbro "RBT-Ratchet"), which "use[s] an O-type joint that snaps onto the Blade, rather than the standard Ratchet joints that rotate to click into place", and files them under `Category:RBT-Ratchets`. That category is a fixed set of five — `3-85`, `4-55`, `7-55`, `9-65`, `M-85` — which all happen to end in 5, but the class is keyed by joint, so it is stored as the explicit set (**R4.5**/**AC-R4.7**) rather than a `HasSuffix(name, "5")` test that would silently accept a future non-RBT "…5" ratchet. Which blade needs one (ClockMirage, stock `ClockMirage 9-65B`) is not on the wiki and stays hand-encoded. |
| D53 | **The club kit's dark green `#003333` and khaki `#F0E1C3` enter the palette (extends D42), used the way the jersey uses them: green as chrome, khaki as a flat panel with green ink on it, white for the marks.** The kit is a dark green field with ivory side panels and a white badge/wordmark trimmed in white piping, so the app mirrors that distribution rather than sprinkling the colours as accents. **Dark green is the ground and the chrome:** `--bg` is the kit green (and the `theme-color` meta with it), because ivory panels on pure black read as bright cards floating in a void — the app felt dark — whereas the jersey is a green field carrying ivory shapes. The sticky topbar carries `--chrome`, painted on a viewport-wide `::before` rather than the bar itself — `.app` is a 1040px column, so tinting the 1072px bar made the chrome a green slab floating mid-screen (the near-black glass it replaced had hidden that); its bottom edge is a white hairline, the kit's piping. **Khaki is a surface:** `.panel--cream` (an ivory panel with `--on-khaki` ink), `.card` and `.auth-card` all carry it, so the leaderboard, the event cards, the deck forms and the admin review/matches panels are all cream. It works by **inverting the design tokens** on the surface — `--surface*`, `--border*`, `--fg`/`--muted`/`--faint` and the lime/ok/danger families all re-point to a light scheme, plus `color-scheme: light` for native controls — so every child surface and label flips at once instead of needing per-component overrides (the payoff of D45). Only the states the tokens cannot reach are patched by hand (the literal rgba hovers on ghost buttons, inputs and board rows, the shimmer bands, and the alert inks and status pills, whose per-instance `--dot` colours would otherwise be light-on-light). **White carries the marks:** `--mark` for the brand tag, white piping under the chrome. Cream never appears as a free-standing button (a cream `.btn--khaki` was tried and dropped — on the kit cream is a shape, not an accent), and the page-foot green wash was dropped too. Tokens live in `frontend/app/globals.css`; no component carries a hex. |

---

## 12. Roadmap

| Phase | Scope | Status |
|---|---|---|
| **RP engine** | Pure Elo engine — curve, progressive K, floor, calibration, guests (R8) | **done** (`internal/rating`) |
| **Standings** | Rank Points storage (per season), rated-match recording, band assignment, `GET /api/leaderboard` (R9) | **done** (`internal/standings`) |
| **Homepage** | The public homepage *is* the leaderboard — bands, top 10, own row highlighted; signing in is opt-in (D20) | **done** |
| **Core loop** | Auth, seasons/events, open registration, deck + deck photo, admin accept, QR scan → Challonge add (R1–R7) | **done** |
| **Results sync** | Challonge's finished matches → RP, admin-triggered + idempotent (R10) | **done** (`internal/ratingsync`) |
| **Backlog** | Caste/guard & challenge matches, tournament summary, QRIS, AI part recognition, WhatsApp forward | later |

---

## 13. Open questions

1. **[open]** WhatsApp forward (§9.2): recipient/number, template copy, consent — resolved when credentials exist.

*Closed:* the leaderboard pool — **RP-calibrated players** only, no separate window (D24/D25/R9.3); the QR lifetime — need not be single-use (D39); the proof code's visibility gate — **deck submission**, not acceptance (D47); where a scan lands — **its own `/scan` page**, not the app (D48); the `is_rated` gate (D36); match history visibility — **login-only** (D40); the deck lock — **dropped** (D41); the Beyblade X catalog seed list — **scraped from the wiki's Takara Tomy lists** (R7.2/D49); ratchet-integrated bits — **their own part type, offered in both pickers with the fields paired** (R4.5/AC-R4.8/D49); whether an admin can hand-enter a CX bey — **yes, the admin record form now shares the participant pickers** (AC-R4.9/D49); whether a part may repeat within a deck — **no, a 3on3 deck is three beys with different parts** (R4.10/AC-R4.10/D51); what "simple ratchet" means — **the wiki's Simple Type Ratchet (RBT), a fixed set of five** (AC-R4.7/D52); the duplicate English blade names left by the pre-scrape seed — **the legacy spellings are retired at boot** (R7.4/AC-R7.4/D50).
