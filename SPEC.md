# Beytenzorg — specification

> One spec, one file. Supersedes the old two-document split (`SPEC.md` +
> `SPEC.v2.md`); those are in git history.
> Status: **living document**. Development is spec-driven: every requirement
> `R*` has acceptance criteria `AC-*`, and tests are written before implementation.
> Decisions accumulate in the [decision log](#11-decision-log) as `D#`.

---

## 1. Purpose

A **leaderboard-first** web app for the Beytenzorg Beyblade X community.

1. The **leaderboard is public and it is the site root, `/`** — Rank Points,
   percentile bands, top 10 highlighted, avatars. No login required (D54/D63);
   `/leaderboard` redirects to `/`, so links already written down still work.
2. Everything else — the event list, a profile, match history, registration, the
   deck, admin — needs an account (D54). A **navbar** navigates between the URLs;
   for a signed-out visitor it offers the board and signing in, nothing else
   (D63). The single exception is an event's **join link** (R2.4), which must open
   for whoever holds it.
3. On tournament day the app replaces the paper flow: scan the event's **join QR**
   to register, walk to the desk, show your **desk QR**. The admin scans it and
   presses one of two buttons — **Verified** or **Arriving Late** — which records
   payment + verification and puts the player in the Challonge bracket, so the
   bracket fills as the desk clears people (D55). Declaring a deck (parts + one
   photo) is **optional**; the desk check uses it when it is there (D58).
4. When the event's Challonge bracket is **finished**, the admin syncs it: every
   match is replayed **from the final to the first**, the season's RP is
   recomputed, and only then does the public board move (D57/D59). An unfinished
   bracket is refused.

---

## 2. Actors & Roles

| Role | Can do |
|---|---|
| **Participant** | Register/login (unique username); join an open event from its link/QR or the event list; **optionally** declare the deck (parts) and upload one deck photo; show the desk QR; view a profile (avatar, RP or *calibrating*, win %, games) and match history; view the public leaderboard. |
| **Admin** | Everything a participant can, plus: create/manage seasons and events; link an event's Challonge bracket; open/close registration; **verify a registration at the desk** — **Verified** or **Arriving Late** (R5), which also adds the player to the bracket; request a retake; manage the parts catalog; sync a **finished** bracket into RP; **disable an account** and see each account's activity (R1.8); **grant the admin role to another account** (R1.6). |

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
- **Tournament (event)** — one tournament day inside a season. Yields **≥8 rated matches per participant** — enough to clear the **5-match** RP calibration gate in a single tournament (R8.4/D69).
- **Deck** — the bey(s) a participant brings; each **bey = 1 Blade + 1 Ratchet + 1 Bit** (parts from the catalog). **Optional** since D58: offered, never required.
- **Verify mark** — what the desk recorded about a registration: **Verified** (the player was at the table) or **Arriving Late** (verified, but not there yet). Both are verified; both enter the bracket (D55).
- **Format (G)** — the event rule for how many beys each player registers (`1G`/`3G`/`4G`/`5G`), stored as the event's `deck_size`.
- **Calibration** — a player's RP is hidden until they have played **≥5 rated matches** (D69). There is **no separate leaderboard window**: bands render from the first calibrated player (D24).
- **Band** — the percentile group a calibrated player sits in: **Top 20%**, **Top 60%**, then **Participant** (the remainder, with no award).
- **Guest** — a Challonge participant with **no account linked to it**, i.e. no registration carrying its Challonge participant id (D34/D37 — never matched by name). Anchored at base RP, never tracked, never calibrated, never on the leaderboard — but their opponent still moves.
- **Proof code** — the unique showable code on a registration; the QR encodes a link carrying it (D39). It is surfaced from **registration** now that the deck is optional (D58, superseding D47), and it is always shown **with the player's username** so the admin can tell whose code they are scanning (D62).
- **Join code** — the event's own short code (R2.4). Its QR opens `/join/<code>`, which is how a player reaches registration on the day.
- **Finished bracket** — a Challonge bracket where **every** match is `complete`. Only a finished bracket may be synced (R10.1); a half-played event never moves the board.
- **Rebuild** — recomputing a season's RP from its stored matches alone (R9.5). `player_ratings` is a **derived cache** of the `matches` table, and the leaderboard is a snapshot of that cache (D59).

---

## 4. Tournament-day flow (core loop)

1. **Admin links the event's bracket** — a tournament in the club's Challonge
   community (D56) — and **opens registration**, sharing the event's **join
   link/QR** (R2.4).
2. **Participant opens the link** — signs in (or makes an account) and joins with
   one tap. Their **desk QR is on their card from that moment**, with their
   username printed with it, because the deck is no longer the gate (D58) and
   because the admin has to see whose code they are scanning (D62).
3. **Optional: the participant declares a deck** — `deck_size` beys (parts) and one
   photo of the whole deck. Skipping it costs them nothing; if they declare it, the
   admin checks the physical beys against the photo at the desk.
4. **The participant shows the QR** and the **admin scans it** → the **desk page**
   opens on that registration (D39/D48). Working the queue and typing the code still
   work; the scan just skips the search.
5. **At the desk** the admin checks the deck against the photo when there is one and
   collects payment (cash or transfer — recorded by hand; there is no payment
   integration, D28).
6. The admin presses **one of two buttons** (D55):
   - **Verified** — the player is at the table and payment is settled.
   - **Arriving Late** — verified without being physically there (checked over chat,
     or they are on their way).

   Either button records *paid + verified* **and adds the player to the event's
   Challonge bracket**, which is how the bracket fills as the desk clears people.
7. **Re-scanning later upgrades the mark**: an **Arriving Late** player who turns up
   is verified again from the same QR, and the mark becomes **Verified** (R5.3). The
   queue can be filtered to exactly the players still marked Arriving Late (R5.6).
8. **When the bracket is finished**, the admin runs the **RP sync** (R10): the
   matches are folded final-first, the season is rebuilt, and the public board moves.

Rules:
- The desk QR is available from **registration**, not from deck submission: with the
  deck optional, the deck can no longer be the gate (D58, supersedes D47).
- **Every QR is labelled with the name it stands for** (D62): the join QR carries the
  event's name, the player's desk QR carries their username, and the desk page heads
  the resolved registration with that username. The admin must be able to read *who*
  is in front of them off the same card they scan — a bare code cannot say.
- A scan opens a **page of its own** (`/scan?code=…`), not the app with the review
  panel below the admin sections: at the desk the registration is the only thing
  that matters, and on a phone nothing should sit between the admin and the player
  (D48). On a narrow screen the registration renders *before* the queue.
- No payment integration: *mark paid* is a manual admin button.
- A deck stays editable until the bracket starts; the "deck lock" (D27) was
  dropped before it was built — see the decision log.
- If the event has **no bracket linked yet**, the desk buttons still verify the
  player (they should not be held up by a configuration problem); the add happens at
  the next sync, and the desk page says so.

---

## 5. Leaderboard (public — `/`, the site root)

- Served at the **site root, `/`**, from `GET /api/leaderboard` (no token); the
  older `/leaderboard` URL redirects to `/` (D54/D63). Signing in is opt-in and only
  adds your own row's highlight.
- Lists **RP-calibrated players only**, sorted by RP descending.
- **Two awarded bands** by RP percentile — **Top 20%** and **Top 60%** — then everyone else in the **Participant** band, which carries **no award**. The top-3 band was removed.
- **The top 10 ranks are highlighted** (podium/emphasis styling) regardless of band.
- Each row: rank, username, **avatar** (the UI's empty-avatar placeholder when the
  player has none — D61), RP, W–L, **win %**. Bands appear as section headers.
- Band sizing: top band = `ceil(20% × N)`, next up to `ceil(60% × N)`, remainder last. **No minimum pool** — a band appears from a single calibrated player, and every band holds at least one player once `N ≥ 3`.
- A signed-in visitor's own row is **highlighted** (lime tint + a `you` chip) — it is not reordered to the top.
- **The board is a snapshot, not a live computation** (D59). It moves only when a
  sync rebuilds a season's ratings (R10), and the read itself is memoized per season
  behind an `ETag` + `Cache-Control` — so a hundred people pulling the page between
  tournaments cost one query, not one each.

---

## 6. Rank Points

- **Elo** (the standard curve — not compressed), **season-only**, base **1200**,
  **constant K = 24** (D57). The progressive ramp is retired: one K, every game.
- **Folded newest-match-first, inside one event.** A Challonge event's matches are
  replayed in **descending bracket play order** — the final first, the group stage
  last. That is the request's rule, and it is what makes an early win count where the
  bracket proved it: a player who beat someone who went on to place is credited
  against the rating that opponent actually finished with, rather than against the
  flat opening rating the sheet would have had at that moment.
- **Per event, never across the season.** The order rule applies *within* an event; a
  season is those events folded in **date order**, so each tournament lands on the
  standings on the day it was played.
- Every match stores its **play order**, so the fold is reproducible from the stored
  results alone — and there is **no randomness anywhere**: the same bracket produces
  the same numbers on every replay.
- Constants: divisor **400** (so a 200-point gap ≈ a 76% expected win), base **1200**,
  **floor 1000, no ceiling**. Ratings cannot fall below the floor; there is no cap,
  because the season reset — not a ceiling — is what prevents runaways.
- A game's **point margin** scales the swing (R8.7/D70): a 4–3 win is worth
  **0.625×** a 4–0, and both sides share the factor so the pair stays zero-sum.
- Only **completed matches from a finished bracket** count: the sync refuses an
  unfinished one (R10.1), so a half-played event never moves the board. Challonge
  stays the bracket tool and the source of match results; sync is **admin-triggered**.
  Every event managed in the app is rated (D36).

---

## 7. Calibration

- **Player:** RP is hidden until **≥5 rated matches** (D69) — well inside one tournament.
  With K now constant (D57) this is **purely a visibility gate**: it decides when a
  player appears on the leaderboard, not how fast their number moves.
- **Leaderboard:** no event threshold — a band renders as soon as one player is calibrated, and a late joiner lands wherever their RP sorts them, not at the bottom by default.
- The player window resets at the start of each season.
- A profile shows *calibrating* with the games still needed rather than a number
  (R11.1) — the gate is the same one that keeps the board honest.

---

## 8. Functional requirements & acceptance criteria

Tests are written against these IDs (R = requirement, AC = acceptance criterion).

### R1 Auth & accounts
- R1.1 Email+password signup/login and Google SSO; JWT session from Go.
- R1.2 Signup collects a **unique username**.
- R1.3 First-account-as-admin bootstrap (while no admin exists).
- R1.6 An existing **admin grants or revokes the admin role in-app**; the **last remaining admin cannot be demoted** (D38).
- R1.7 **Password recovery without email** (D43): a signed-out user **requests** a reset (the answer never reveals whether the email is registered); an **admin issues a one-time temporary password** (shown once, and clearing the request); a signed-in user **changes their own password**, which is how a temp password is replaced.
- R1.8 **Abuse controls** (D60). `register`, `login` and the password-reset request are **rate-limited per IP** (`429` + `Retry-After`); an admin can **disable an account**, which blocks sign-in and re-registration while leaving its match history and registrations intact; and the admin user list reports each account's **activity** — rated games and registrations — so a never-played account is findable in one click.
- **AC-R1.1** Given no session, when a user registers with email+password and username, then an account + valid session are returned and the username is reserved.
- **AC-R1.2** Given an unauthenticated user, when they log in via Google, then an account is created or linked and a session is returned.
- **AC-R1.3** Given a protected endpoint, when no/invalid token is sent, then API returns `401`.
- **AC-R1.4** Given two users, when the second tries to register an already-taken username, then API returns `409`.
- **AC-R1.5** Given a fresh deployment with zero admins, when the first user registers, then that user has role `admin`.
- **AC-R1.6** Given an admin, when they promote a participant, then the role is persisted, the account list shows it, and the promoted user is an admin on their next sign-in (the role rides in the token); given a participant, when they call the user-admin endpoints, then API returns `403`; given the last admin, when they demote themselves, then API returns `409`.
- **AC-R1.7** Given a signed-out user, when they request a reset, then the response is identical whether or not the email exists, and an existing account is flagged in the admin user list; given an admin, when they issue a reset, then a temporary password is returned exactly once, the flag clears, and that password signs in; given a signed-in user, when they change their password, then a wrong current password is `403`, a too-short new one is `422`, and afterwards only the new password works.
- **AC-R1.8** Given one IP sending more than the allowed attempts in a minute to register or login, then the extra requests return `429` with `Retry-After` while another IP is unaffected, and a successful login resets nothing for other callers; given an admin disables a participant, then that account's login is `403`, it cannot register for an event, its past registrations and matches still resolve in the admin views, and the **last admin cannot be disabled** (`409`, the same guard as demotion); given the admin user list filtered to never-played accounts, then only accounts with no rated games and no registration are listed, and each row carries its games/registration counts.

### R2 Seasons & events
- R2.1 Admin creates a **season** (name, start/end). Events belong to exactly one season.
- R2.2 Admin creates an event: season, name, date, location/notes, **price (IDR)**, status (`draft|open|closed|completed`), **format (`deck_size`, default 1G)**, optional **Challonge link**. Every event is rated (D36).
- R2.3 The **event list** shows open/closed events of the current season — **login-only** (D54/D63): the board is the only public page, and the public door into a single event is its join link (R2.4), which opens the event card for whoever holds the link.
- R2.4 Each event carries a short **join code** (8 characters, the proof-code alphabet) minted at creation, unique across events, so registration has a shareable link and QR: `/join/<code>`. `GET /api/join/{code}` resolves it publicly, forgiving case and surrounding spaces the way the proof code does (the path is not `/api/events/join/{code}` only because that overlaps `/api/events/{id}/matches` under Go's routing rules, with neither more specific). The join QR is shared **with the event's name on it** (D62), so a player looking at a shared image knows which tournament it opens.
- R2.5 An event's **Challonge link is a tournament inside the club's community** (`challonge.com/communities/<permalink>/tournaments/<id>`) and every Challonge call is addressed through that community (`CHALLONGE_COMMUNITY`, D56). The app does **not** create tournaments.
- **AC-R2.1** Given an admin, when they create a season and an event (price set, Challonge link optional), then the event appears publicly once `open`, and it carries a join code.
- **AC-R2.2** Given a non-admin, when they call create/update season or event, then API returns `403`.
- **AC-R2.3** Given a draft event, when a participant tries to register, then API rejects with reason.
- **AC-R2.4** Given an open event's join code (in any case, with spaces around it), when it is resolved, then that event is returned without a token; an unknown code is `404`; two events never share a code.
- **AC-R2.5** Given an event linked to a community bracket, when a player is added, then Challonge is called at the **community-scoped** route and the player lands on that bracket; given a link to a tournament that is not in the community, the admin gets a clear "not in this community" error rather than a second bracket appearing.

### R3 Registration + proof code
- R3.1 A logged-in participant registers for an `open` event once — from the event's **join link/QR** (R2.4), the event list, or the desk. No deck is required to register (D58).
- R3.2 A unique **proof code** is generated at registration and **surfaced from then on** (D58, superseding D47): the deck can no longer be what gates the desk QR, because the deck is optional. The card renders the code **with the player's username above or below the QR** (D62) — the desk check is "is this the right player?", and a code with no name on it cannot answer that.
- **AC-R3.1** Given an open event, when a participant registers, then a `registered` registration with a unique code is created.
- **AC-R3.2** Given a second registration for the same event+user, then API returns `409`.
- **AC-R3.3** Given a `registered` registration with no deck at all, when the participant fetches it, then the proof code/QR **is** returned — with the owner's username (D62) — and it stays returned for as long as the registration is live; given a `cancelled` registration, then it is not.
- **AC-R3.4** Given a join code, when a signed-in participant registers through it, then they end up with a normal registration for that event (and a second attempt is `409`, as in AC-R3.2).

### R4 Deck submission (participant)
- R4.1 **The deck is optional** (D58). A participant **may** declare, per registration, up to the event's **`deck_size` beys** — each bey = **parts only** (Blade + Ratchet + Bit from catalog) — and **may** upload the whole deck **photographed once** as a single image (D18). Status → `submitted` on the first bey or the deck photo; leaving both out is a perfectly valid registration, and nothing about the desk flow waits on them.
- R4.2 Deck-photo upload validated (image type/size); every bey's parts validated against the catalog.
- R4.3 The deck form is **all-at-once, not one bey at a time**: a registration missing *k* beys renders *k* bey rows together, so a 3G deck shows all three slots in one pass. Each row is one bey in any of the shapes R4.5 allows; a row that is partly filled blocks submission with a named error rather than being silently dropped, and one submit posts every complete row.
- R4.4 Part inputs are **searchable and sorted A→Z**. The catalog is large enough that a native `<select>` is unusable on a phone, so each part field is a filtered text input backed by the catalog names (R7.1).
- R4.5 A bey is one of three shapes (D49). **Basic/Unique:** Blade + Ratchet + Bit. **CX:** Chip + Main or Metal Blade + Assist Blade + Ratchet + Bit. **Ratchet-integrated:** a Ratchet-Integrated Blade + Bit, with no ratchet at all. In the deck form the **blade is chosen first and decides the shape** — that ordering is what makes both directions of the Expand rule hold on their own: a plain CX blade renders the over-blade slot **locked**, and the over-blade slot does not appear at all until an Expand (Metal) blade is chosen, so an Over Blade can never be paired with a non-Expand blade. Two hand-known restrictions ride on top: **ClockMirage takes only a Simple Type Ratchet** (the "RBT" joint — D52), and a ratchet-integrated blade rejects a separate ratchet. A **Ratchet-Integrated Bit** (`Turbo`, `Operate`) is the mirror case: it is a bit that brings its own ratchet, so it is offered in **both** the Ratchet and the Bit list, and the two fields are **paired** — picking it in either fills the other, and changing either one back clears the pair. The form checks each rule for an immediate message and the API re-checks it, because the admin can record parts from their own device too.
- **AC-R4.1** Given a `registered` registration, when the participant declares valid parts for ≥1 bey and uploads a valid deck photo, then status becomes `submitted` and beys + photo are stored; given a participant who declares nothing, then the registration stays `registered`, keeps its proof code (AC-R3.3), and can still be verified at the desk (AC-R5.2).
- **AC-R4.2** Given an unknown catalog part id, or a non-image/oversized deck-photo upload, then API returns `422` and status is unchanged.
- **AC-R4.3** Given a `deck_size` > 1 (e.g. 3G) registration, when the participant tries to declare more than `deck_size` beys, then API returns `422` (`ErrDeckFull`) and no extra bey is stored.
- **AC-R4.4** Given a 3G registration with 0 beys declared, when the participant opens the deck card, then three bey rows are shown at once; given 1 bey already declared, then two rows are shown.
- **AC-R4.5** Given a row with only some of the parts its line asks for chosen, when the participant submits, then the form reports which bey is half filled in and posts nothing.
- **AC-R4.6** Given `BahamutBlitz BK1-50I` (chip Bahamut, Metal blade Blitz, Over blade Break, Assist Knuckle, ratchet 1-50, bit Ignition), when declared, then it is stored and returned with all six parts. Given an Over Blade on a non-Expand main blade, then `422` (`ErrOverBladeNeedsExpand`). Given a ratchet-integrated blade with a separate ratchet, or a CX blade without a chip/assist, then `422` (`ErrBeyComposition`).
- R4.10 A deck's parts are **all different**: a 3on3 deck is "three Beyblades with different parts", so no catalog part may appear in two beys of the same registration (D51). The rule spans the whole deck — every slot of every bey (blade, chip, over blade, assist blade, ratchet, bit) — and a ratchet-integrated bit counts once even though it fills two slots. Both the deck form (the pickers hide parts the deck already uses) and the API enforce it; the API error names the repeated part.
- **AC-R4.7** Given `ClockMirage` with a standard `9-60` ratchet, then `422` (`ErrRatchetRestricted`); with any Simple Type Ratchet (`9-65`, `3-85`, `4-55`, `7-55`, `M-85`), then it is stored. A ratchet-integrated bit (which brings a standard ratchet) is also refused.
- **AC-R4.8** Given a Ratchet-Integrated Bit (`Turbo`/`Operate`) chosen in the deck form's Ratchet or Bit field, then the other field is filled with the same part; changing either field clears the other. On submit, `PegasusBlast ATr` (chip Pegasus, main blade Blast, assist Assault, bit Turbo) is stored with `ratchet_id` empty; supplying a *different* ratchet alongside the ratchet-bit is rejected with `422` (`ErrBeyComposition`).
- **AC-R4.9** Given an admin opening "record a bey's parts myself" (R5.4), then the form offers the same pickers as the participant deck form — blade/main blade, chip, over blade, assist blade, ratchet and bit — so the admin can hand-enter a CX or ratchet-integrated bey, not only Basic.
- **AC-R4.10** Given a 3G registration whose first bey uses `DranSword`, when the participant declares a second bey that also uses `DranSword`, then API returns `422` (`ErrPartRepeated`, naming `DranSword`) and no bey is stored; a second bey with entirely different parts is accepted. Given an admin *editing* an existing bey without changing its parts, then it is not treated as colliding with itself.

### R5 Admin verification at the desk (paid + verify + bracket)
- R5.1 The desk page shows the registration with its declared parts and its single deck photo **when it has them** — both are optional (D58) — and shows nothing where they are absent.
- R5.2 The desk action is a **pair of buttons** (D55): **Verified** (the player is at the table; payment settled and any deck checked) and **Arriving Late** (verified without being there — checked over chat, or on the way). Either one records *paid + verified* **and adds the player to the event's Challonge bracket** (R6.1), so the bracket fills as the desk verifies people.
- R5.3 The mark is **changeable in the upgrade direction**: as long as the player has not been marked Verified, re-scanning their QR shows the registration with the buttons again, and pressing **Verified** upgrades an Arriving Late player. Re-pressing the mark they already have changes nothing.
- R5.4 Admin actions that remain, and that matter only when a deck was declared: **request retake** (note + back to `submitted`), **record/correct a bey's parts**, and **capture the deck photo** themselves.
- R5.5 The admin resolves a participant's **proof code** — scanned from their QR or typed — straight to that registration, instead of matching a username by eye in the queue (D39). This is how the desk check starts: the code is on the participant's card from registration (D58), and a scan opens the **desk page** (`/scan?code=…`) with the registration and nothing above it (D48). The player's **username is the heading of the resolved registration**, rendered with the code (D62), so a mis-scanned or mistyped code is obvious *before* either button is pressed.
- R5.6 The event queue carries each registration's **verify mark**, **flags** the players still marked Arriving Late, and can be **filtered** to exactly those (`?mark=arriving_late`) — the short list of people to chase — while the unfiltered queue orders them first.
- R5.7 On verification, forward the record to the configured WhatsApp adapter when a deck photo exists (mock in dev/test; deferred in production — D31).
- **AC-R5.1** Given a `registered` or `submitted` registration, when the admin presses **Verified** or **Arriving Late**, then the status becomes `confirmed`, the mark is stored, `confirmed_at` is set, and the player is added to the bracket (`added_to_bracket`, Challonge participant id stored) — one action at the desk, not two.
- **AC-R5.2** Given a registration with **no deck at all** — no beys, no photo — when the admin presses either button, then it verifies exactly as a full deck does (superseding the old full-deck gate, D58); given the event has no bracket linked yet, then the registration is still `confirmed` and the response says the add will happen on the next sync.
- **AC-R5.3** Given admin "request retake" on a registration that has a deck photo, then the status reverts to `submitted` with the admin's note attached; a registration with no photo cannot be sent for a retake (`422`).
- **AC-R5.4** Given a successful verification with a deck photo present, when the WhatsApp adapter is enabled, then a send is recorded (photo, username, event, parts); failures log and do not block the verification.
- **AC-R5.5** Given a non-admin, when they call verify/retake/capture, then API returns `403`.
- **AC-R5.6** Given a registration already marked Arriving Late and already in the bracket, when the admin presses **Verified** from a re-scan, then the mark becomes Verified, the status stays `added_to_bracket`, and **no second Challonge participant is created**; given the queue filtered by `mark=arriving_late`, then only not-yet-upgraded late players are listed.
- **AC-R5.7** Given a proof code, when an admin resolves it (case and surrounding spaces forgiven), then the same registration detail the review queue serves is returned — the **player's username** and the mark included — an unknown code returns `404`, and a non-admin `403`.

### R6 Challonge add & bracket
- R6.1 The desk verification **pushes the participant into the event's Challonge bracket** — **by their app username**, the only name the app knows — and stores the returned Challonge participant id → `added_to_bracket`. **No Challonge username is collected anywhere** (D56).
- R6.2 The bracket is one the **admin created in the club's community** on Challonge and **linked to the event by URL** (R2.5). The app never creates, renames or deletes a tournament; an event with no link simply has no bracket yet (the desk still verifies — R5.2).
- R6.3 Challonge errors surface clearly; state stays retryable. A failure to add never un-verifies the player.
- R6.5 From an **event card**, the admin can run one idempotent action that **adds every verified participant** (`confirmed`) to the linked bracket — never unverified ones, and never twice (`added_to_bracket` ones are skipped). Response summarises the run: bracket link, added / already-added / not-verified counts, and any per-registration failures (which stay retryable).
- R6.6 From an **event card**, any **signed-in** user can **view all matches** played on the event's bracket — every round of the group stage and the double-elimination top cut — fully paginated from Challonge (so none are silently dropped), resolved with the players' names, scores, winner and **draw** flag, and grouped by stage. Match history is login-only (D40); the *results* are public, the endpoint is not.
- **AC-R6.1** Given a `confirmed` registration for an event with a community bracket link, when the admin verifies it (R5.2) or adds it, then a Challonge participant **named with the app username** is created through the community-scoped route, the id is stored, and the status becomes `added_to_bracket`.
- **AC-R6.2** Given a `confirmed` registration for an event with **no** bracket link, when the admin presses a desk button, then the player is verified and stays `confirmed` (no tournament is created anywhere), and the event-card sync adds them once a bracket is linked.
- **AC-R6.3** Given Challonge unreachable/erroring, when the admin adds or verifies, then API returns a clear error and the registration remains `confirmed` (retryable) with its verify mark intact.
- **AC-R6.5** Given an event card for an event whose bracket is linked and which has `confirmed` participants, when admin runs the sync action, then every un-bracketed `confirmed` participant is added once and the response reports added / already-added / not-verified counts.
- **AC-R6.6** Given a signed-in user opens an event that has a linked bracket, when they request "view all matches", then the API returns **every** match on the bracket (both stages, paged until exhausted) with each side resolved to a player name, its scores, stage label, winner and draw flag — a 0–0 is a scoreless no-show, so neither side is marked as the winner even when Challonge carries a `winner_id`, and the sync leaves it unrated (R10.4).
- **AC-R6.7** Given an event with no bracket, or Challonge unreachable, when a user requests matches, then the API returns an empty match list / a clear `502` respectively — never a partial list.

*(The old R6.4 "create/seed a separate Stage 2" is superseded: the bracket **is** the two-stage format (round-robin groups → double-elimination top cut), so there is no separate second tournament to seed. Who sets that format changed with D56: the **admin** builds the bracket on Challonge — where the club already runs it — and links it, rather than the app auto-creating it.)*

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
| R8.2 | K is a **constant 24** for every rated game (D57). The progressive ramp is retired: there is no per-game K, and nothing about a game's K depends on how many games the player has played. |
| R8.3 | Ratings are clamped at the **floor of 1000** and never fall below it. There is no ceiling. |
| R8.4 | A player is **calibrated** (and therefore leaderboard-eligible) once they have played **≥5** rated games this season (D69). With K constant this is now only a **visibility gate** (R7). |
| R8.5 | A game between two tracked players scores **both** sides against the other's **pre-match** rating, so neither delta — nor the pair of resulting ratings — depends on which side is scored first. |
| R8.6 | A **guest** opponent (D34) plays at the anchor rating (1200). The guest is never tracked or calibrated; the tracked player's result is scored normally against 1200. |
| R8.7 | A game's **point margin** scales its swing: `Δ = c · K · (S − E)`, with `c = 1 − 0.5 · (1 − min(diff, 4) / 4)`, where `diff` is the winner's rounds minus the loser's. A 4–3 is **0.625×**, 4–2 **0.75×**, 4–1 **0.875×**, and 4–0 or better **1×**; both sides use the same `c`, so a decisive game stays zero-sum. A match with no stored score (recorded before margins existed) uses `c = 1`, the full swing. Both round totals are parsed from Challonge's score string (`"4 - 3"`) and stored on the match row; the history prints them from the reader's side (R11.2/D70). |

**Acceptance criteria**

- **AC-R8.1** — `Expected(1200,1200) = 0.5`; `Expected(1400,1200) ≈ 0.760`; `Expected(a,b) + Expected(b,a) = 1`. Any player winning at even ratings gains exactly 12; losing drops exactly 12; a draw leaves the rating unchanged and records a draw.
- **AC-R8.2** — `K` is 24 for every game: a player's **first** rated game and their fiftieth are scored with the same K, so a first-game win is `+12` and a first-game loss is `−12`. `Calibrated(CalibrationGames−1)` is false while `Calibrated(CalibrationGames)` is true.
- **AC-R8.3** — a player at the floor who loses stays at exactly 1000; a player just above the floor whose loss would cross it is clamped up to 1000.
- **AC-R8.4** — `Calibrated(4) = false`, `Calibrated(5) = true`.
- **AC-R8.5** — `ApplyPair` on two equal players moves them by +12/−12, and neither delta depends on which side is passed first — including in the first game of a season (K is the same for both).
- **AC-R8.6** — `GuestRating = BaseRating`; a tracked player beating a guest at 1200 gains 12 and the guest anchor is unmodified; a player winning all 5 calibration games against guests rises monotonically — the first win is +12, the fifth about +10.4, summing to **1256.01**, because the anchor never moves and each win is therefore worth a little less than the last — and ends calibrated.
- **AC-R8.7** — `MarginCoefficient` maps 0/unknown → 1, 1 → 0.625, 2 → 0.75, 3 → 0.875, and ≥4 → 1 (a negative margin is treated as unknown); a 4–3 between two new players at 1200 leaves them at 1207.5 / 1192.5 (zero-sum, displayed as 1208 / 1193 and stored as **+8 / −7** deltas under D64), while a 4–0 leaves 1212 / 1188; the unweighted engine is exactly reproduced when the margin is unknown; and a sync of a row scored `"4 - 3"` stores the totals as **A 4 / B 3**, while one with no score stores **0 / 0** and moves the full 12.

### R9 Standings & leaderboard (`internal/standings`)
The service owns *what a season's ratings are*: it records rated matches, **rebuilds** the season from them (R9.5), and serves the public board from that cache (R9.6). The store gains `GetPlayerRating`, `ListSeasonRatings`, `ReplaceSeasonRatings`, `RecordMatch`, `RecordMatches`, `DeleteMatches`, `UpdateMatchOrdering`, `GetMatchByExternalID`, `SetMatchRPDeltas`, `ListMatchesBySeason` and `ListEventsBySeason`; the HTTP surface is `GET /api/leaderboard`. Recording and rating are two steps: `RecordResult` writes only the match row, and `Rebuild` is what turns rows into RP — so `ReplaceSeasonRatings` is a wholesale rewrite of the season's cache and `SetMatchRPDeltas` stamps the ±RP the history reads.

| # | Requirement |
|---|---|
| R9.1 | Record one completed rated match **with its bracket play order**: the match row is the season's source of truth, and the ratings that follow from it are derivable. A side with no account is a **guest** (D34) — anchored at base RP and never given a rating row. |
| R9.2 | Recording the same `(source, external id)` twice changes nothing — a re-run of a sync is safe — and a match row is written **once**, atomically, so a half-written result can never exist. |
| R9.3 | Serve a season's leaderboard: **RP-calibrated players only**, RP descending, in three bands — Top 20%, Top 60%, and **Participant** (unawarded) — with the **top 10** ranks flagged and each row's **win %** and avatar path included. |
| R9.4 | The leaderboard endpoint is **public** (no token), backing the site root `/`, and defaults to the current season when `season_id` is omitted (D54/D63). |
| R9.5 | **Rebuild.** `Rebuild(seasonID)` recomputes every player's season state **from the stored matches alone** — the season's events in date order, each event's **top cut before its group stage**, and inside a stage **the match recorded last first** (the bracket's own `played_at`), falling back to **descending play order** for rows with no timestamp, every player starting from base 1200, K constant (R6) — and rewrites `player_ratings`, storing each match's **±RP** on the match row for the history view (R11.2). It is deterministic: the same matches always produce the same numbers. |
| R9.6 | **Snapshot.** The leaderboard read is memoized per season and served with an `ETag` + `Cache-Control`; a rebuild invalidates it and a conditional request that matches returns `304`. Between syncs the board is never recomputed. |

**Acceptance criteria**

- **AC-R9.1** — a first-game win between two new accounts on the season's base rating scores 1212 / 1188 with W–L recorded, and both match and ratings are readable afterwards. A match with a guest side moves only the tracked player (1188 on a loss), and no rating row exists for the guest. The recorded match keeps the play order it was reported with.
- **AC-R9.2** — re-applying a match with the same external id reports *not applied*, returns the already-recorded result, and leaves one row in the matches table. A match with no external id is never deduplicated.
- **AC-R9.3** — with `N = 12` calibrated players the bands hold `ceil(20%·N) = 3`, `ceil(60%·N) − 3 = 5` and the remaining 4; ranks 1–10 are flagged and 11–12 are not. Bands always partition the pool, and once `N ≥ 3` no band is empty. Only calibrated players are listed, and they alone form the percentile pool. Equal RP is ordered by username so the board never reshuffles. Every row carries a win % (`wins / games`) and an avatar path (empty when the player has none).
- **AC-R9.4** — an anonymous `GET /api/leaderboard` returns 200 with the current season; an empty season returns 200 with three empty bands; an unknown `season_id` returns 404.
- **AC-R9.5** — rebuilding a season twice changes nothing (no randomness, no drift), and the stored ±RP of every match sums into the players' final ratings; deleting one match and rebuilding lowers exactly the two players it involved; a rebuild after a late event leaves earlier events' contributions unchanged. Inside one stage, a match recorded later folds first even when its play order is lower: the lower-play-order match recorded at 09:00 and the higher-play-order match recorded at 11:00 leave the 11:00 match's winner with the same ±RP it would carry as the newest result.
- **AC-R9.6** — two reads of the same season inside the cache window are served from the memo (the store is read once), a rebuild makes the next read recompute, and a request carrying the current `ETag` returns `304` with no body.

### R10 Challonge result sync (`internal/ratingsync`)
Challonge stays the bracket tool and the source of match results (D4); the sync is **admin-triggered**. The service reads the event's already-resolved match list (R6.6), links each participant back to an account through the registration the desk add wrote (`ChallongeParticipantID`, R6), **records** the finished matches with their stage, play order and recorded time, and then asks the standings service to **rebuild the season** (R9.5) — which is the only thing that moves the public board. HTTP surface: `POST /api/admin/events/{id}/sync-ratings`.

| # | Requirement |
|---|---|
| R10.1 | **A bracket must be finished to be synced.** Every match on it must be `complete`; otherwise the sync is refused with `ErrBracketUnfinished` and **nothing at all** is recorded — a half-played event can never move the board. An event with no bracket linked is an empty summary, not an error. |
| R10.2 | Each recorded match carries its **stage** (`group` or `bracket`/top cut), its **bracket play order** (`suggested_play_order`) and **when the bracket recorded the result** (`timestamps.updated_at`, stored as `played_at`), so the newest-match-first fold (§6, R9.5) is reproducible from the stored results rather than from the order a call happened to arrive in. Stage is compared **before** the other keys because Challonge restarts `suggested_play_order` at each stage; inside a stage the recorded time is what orders matches finished out of suggested order, and play order remains the fallback for a row with no timestamp. A re-sync refreshes the bracket-owned stage, play order, recorded time and score on an already-recorded match (the result is never counted twice, but it is kept true to the bracket). |
| R10.3 | A participant is linked to an account **only** by the Challonge participant id on one of the event's registrations. A participant with no such registration is a **guest** (D34) — anchored at base RP, never tracked — and is reported to the admin; the tracked opponent still moves. |
| R10.4 | The sync is **idempotent**, so re-running it never rates a match twice. A **draw** — Challonge's `tie` flag, or a scoreless **0–0** result — is a **no-show, not a game**, even when Challonge carries a `winner_id` so its bracket can advance: it is **left out of Rank Points entirely** and counted as a draw. A **played match against a guest or an early leaver still counts** normally — only the scoreless result is ignored; a 4–2 win over someone who left is a real result. A previously recorded draw is **deleted** on re-sync (`DeleteMatches` by source + external id) and the rebuild drops its RP, so the button repairs a board rated under an older rule. Matches that cannot move RP — a bye, a finished match with no decided winner, a guest-vs-guest pairing — are **skipped** and counted, never recorded. Recording is **one batch** (one store roundtrip for the whole bracket), so a large event cannot outlive the request timeout. |
| R10.5 | After recording, the season is **rebuilt** (R9.5) and the leaderboard snapshot (R9.6) is invalidated — so the board moves only when a finished bracket is synced. A rebuild that changes nothing reports no movement. |
| R10.6 | A run reports the bracket link, total and completed matches, newly recorded, already recorded, scoreless matches left unrated, previously recorded scoreless rows removed, skipped, the distinct players whose RP moved, and the guest names. An event with **no bracket** is an empty summary, not an error. |

**Acceptance criteria**

- **AC-R10.1** — an event whose bracket has an `open` match is refused with `ErrBracketUnfinished` (`409`), records nothing, and leaves every rating untouched; once that match is completed, the same sync records the whole bracket. An event with no bracket returns an empty summary with no error; the route is admin-only (401 anonymous, 403 non-admin) and an unknown event is 404.
- **AC-R10.2** — for a bracket whose **final** is match #150 and whose **group** match is #1: with the same two players playing the group match (A beats B) and the final (B beats A), the final-first fold leaves **A 1201 / B 1199**; replaying the same two matches in played order leaves **B 1201 / A 1199**. The numbers pin the order rule, and repeating the sync reproduces them exactly. The stage outranks play order: a **top-cut final at play order 2** still folds before the **group stage's last round at play order 27**, because each Challonge stage restarts its numbering — the final's own ±RP is 12 rather than the 11 it would carry if the group match had been folded first. Inside a stage the recorded time outranks play order: a match recorded at 11:00 folds before one recorded at 09:00, and its side's ±RP reflects being replayed first. The recorded time survives the round trip to the database and the history.
- **AC-R10.3** — an unlinked participant appears in `guests`, gets no rating row, and the linked opponent still moves (losing to the guest drops them to 1188). Only the Challonge participant id links an account, so a participant added to the bracket by hand is a guest rather than a guess.
- **AC-R10.4** — a second run of the same bracket reports `already_rated` with `recorded = 0` and leaves the ratings exactly where the first run put them; byes, undecided non-draws and guest-vs-guest matches count toward `skipped` and create no row. A **0–0** match between two linked players, even with a Challonge `winner_id`, creates **no match row and no ratings** — it is reported as a draw, and neither player has a game. A played **4–2** match against a guest is still recorded and moves the linked player. When a previously recorded 4–2 result is corrected to 0–0, the re-sync deletes that row (`removed = 1`), and the rebuild drops both players from the board. The whole bracket is written in a single store call.
- **AC-R10.5** — after a first sync, the leaderboard reflects only calibrated players moved by that event; a second sync of an unchanged bracket leaves every rating identical.

### R11 Player profile & match history (login-only)
The service owns *what a profile says* (`internal/profile`): it composes the
account, the avatar, the standings board and the stored ±RP of each match, and
computes no number of its own — the rank, band and RP come off the board, so a
card and the leaderboard can never disagree. The store gains `SetUserAvatar`,
`UserAvatar`, `HasUserAvatar` and the ±RP columns on `matches`; the HTTP surface
is `GET /api/users/{id}/profile`, `GET /api/users/{id}/matches`,
`PUT /api/me/avatar` and the public `GET /api/users/{id}/avatar`.

- R11.1 A signed-in user can open **any** player's profile: username, **avatar**, current RP — or **calibrating** with the games still needed — wins/losses/draws, games played, **win %**, and, once calibrated, their rank and band.
- R11.2 The profile carries the player's **match history**, newest first: the **opponent**, the **score** from the player's side (their rounds first — a 4–3 win reads 4–3 here and 3–4 on the opponent's page, R8.7), the **±RP** that match moved them, the **event** it belongs to, the **stage** it was played in (**Group stage** or **Top cut**, R10.2), the event's **date** and the **timestamp when the bracket recorded the match** (`played_at`, when known). It reads in the order the season was graded (D57): events latest first, the top cut before the group stage inside an event, and inside a stage the **recorded time descending** — the last match played first — falling back to play order descending for a row with no timestamp. The RP trend graph walks that same list in that same order, so the line and the rows describe one sequence. The ±RP is the replay's own arithmetic (R9.5), stored on the match when the season is rebuilt — not recomputed per page view.
- R11.3 A player can upload an **avatar** (`PUT /api/me/avatar`, the same image validation as a deck photo, replacing any previous one). It is served by `GET /api/users/{id}/avatar`, which — because the **public** leaderboard renders it — is the one public per-player image (D61, confirmed by D63). No avatar means `404`, and the client draws its empty-avatar placeholder.
- R11.4 Profiles, history and avatar uploads are **login-only** (D40/D54): the leaderboard is the single public surface; a guest has no profile at all.
- R11.5 An **uncalibrated** player's profile carries **no RP, rank or band** — not even their own: the season row holds a number they have not earned a place with yet, so the card shows the games still needed instead (D23/D25). The API answers `rating: null`, `rank: null`, `band: ""` plus `games_needed`; a calibrated card answers all three.
- **AC-R11.1** — a signed-in caller opening a calibrated player's profile gets their RP, record, win % and rank; opening an uncalibrated player's profile gets `calibrating` plus the games still needed (no RP); opening one's own profile and someone else's use the same endpoints.
- **AC-R11.2** — a history for a player with 3 matches returns 3 rows, each naming the opponent (a guest's bracket name counts), the event, the stage, the date and the recorded timestamp (`played_at`, `null` when unknown), with the score's round totals oriented to that player (`points_for` / `points_against` — the same match is 4–3 for the winner and 3–4 for the loser, `0 / 0` when unknown), and with ±RP summing to the change in their RP across those matches (`null` for a side that was a guest); the rows arrive newest first, top cut before group stage, and inside a stage by recorded time descending; an anonymous request is `401`.
- **AC-R11.3** — uploading a non-image or oversized avatar is `422` and leaves the previous avatar in place; after a successful upload the avatar URL returns the new bytes, and a player who has never uploaded one returns `404`.
- **AC-R11.4** — profile and history endpoints are `401` without a token and readable with one; the avatar endpoint returns bytes without a token (AC-R11.3's `404` case included) because the public board renders it.

### R12 How-to-play guide (public)
- R12.1 A **public** guide at `/how-to` walks a new player through the whole loop in tournament-day order: create an account → join an event → show the desk QR → play the bracket → receive Rank Points after the admin sync → read the profile and match history. It explains **how RP is scored** — every season starts at 1200, a stronger opponent is worth more, the **score difference** (not the raw score) scales the swing (1 point = 0.625×, so 6–3 and 4–1 are identical; 4+ points = 1×), both sides move together, a 0–0 is unrated, and a worked 4–0 / 4–3 example — and answers the common confusions (RP still hidden, a 0–0 match missing, the optional deck, password recovery, the bands, and the 1000 floor with no ceiling). It links to the real screens it describes, and the navbar offers it to signed-out and signed-in visitors alike (D71).
- **AC-R12.1** — `/how-to` renders without a token; the signed-out navbar carries **How to play** beside **Leaderboard**; and the page names the actual next action for each step (`/register`, `/events`, `/me/registrations`, `/me`) and the real rules — the 1200 start, the difference-based multipliers (6–3 = 4–1), five rated matches calibrate, a scoreless 0–0 is unrated, RP never falls below 1000 and has no ceiling, and the deck is optional.

---

## 9. Integrations & deferred items

### 9.1 Challonge (v2.1, JSON:API)
- The event maps to **one Challonge tournament** in the two-stage format (round-robin groups → double-elimination top cut), which the **admin builds inside the club's Challonge community** and links to the event by URL (D56). The app does not create tournaments.
- **Every call is community-scoped**: `/communities/<permalink>/tournaments/<id>/…`, with the permalink from **`CHALLONGE_COMMUNITY`** (`Beytenzorg`). The plain `/tournaments/{id}` route 404s for a community bracket — the reason the first attempts failed — even though the key is authorised for the community.
- Used for: add participant (**username only** — no email, which Challonge treats as a pending invitation); read the participant list; read the match list (both stages, **with `suggested_play_order`**) for "view all matches" and for the result sync.
- Authenticated as the account owner with `CHALLONGE_API_KEY` via the documented headers (`Authorization-Type: v1` + `Authorization: <key>`). A missing key or permalink fails with a clear retryable error rather than silently skipping the bracket.

### 9.2 WhatsApp (record forward)
- The **deck photo** of a verified player forwarded on verification to a configured WhatsApp recipient.
- **Adapter-based:** mock in dev/test; the real implementation is **deferred** (D31). Failures never block a verification.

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

- Go: REST + JWT (Google OAuth + email/password), domain services (auth, events, registration, check-in, Challonge client, rating engine, standings, ratingsync), Postgres (with an in-memory store for tests). The rate limiter (R1.8) is a small in-process token bucket in the API layer — one instance, so no shared state is needed, and the client IP it counts against arrives in `X-Forwarded-For`, which the Next proxy forwards from the platform's edge.
- Next.js: the **public board at `/`** (with `/leaderboard` redirecting to it), a **navbar** across the pages (board · events · my registrations · profile, plus admin for admins), auth, events + join (`/join/<code>`), the profile and history (login-only), admin flows, and the desk-scan page (`/scan`).
- Deploy: Vercel (frontend) + Northflank (Go API) + Neon (Postgres). Both auto-deploy on push to `main`.

---

## 11. Decision log

**Carried forward (still in force):** D1 (Next.js frontend), D2 (Go + Postgres), D4 (Challonge stays the bracket tool), D5 (event creation), D6 (photo-first check-in — now "photo if you like": the deck is optional, D58), D7 (the desk is **one** action covering *paid* + *verified* — it grew a **verify mark**, it did not grow a second step, D55), D11 (Beyblade X parts model, unique username), D17 (G-count `deck_size`), D18 (one deck photo per registration).

**Superseded:** D3 (Azure → the free-tier stack: Vercel + Northflank + Neon), D8 (WhatsApp forward — deferred, D31), D13 (naming → **RP**), D14 (≥5 matches → 8-game calibration + percentile bands), D15 (two-stage bracket detail — the bracket **is** the two-stage format, D56), D16 (no QRIS integration; manual mark-paid), D19 (Challonge v2.1 via `CHALLONGE_API_KEY` — the client and its headers stand, but the **auto-create** half is retired by D56), D26 (tournament-day flow — rewritten by D55/D56/D58), D27 (deck lock — **dropped**, see below), D32 (progressive K — replaced by the constant K=24, D57).

**New:**

| # | Decision |
|---|---|
| D20 | **Leaderboard-first.** The public entry point is the season leaderboard; login is required for everything else. *(The board has since moved to its own URL — D54.)* |
| D21 | The player-facing rating is **Rank Points (RP)**; the engine underneath is standard Elo (divisor 400 — D33). |
| D22 | A season is **~3 months**; RP and calibration reset to base **1200** at season start. |
| D23 | **One calibration:** a player's RP is hidden until **≥8 rated matches** (lowered to **5** by D69). Bands have no separate seeding window — they render from the first calibrated player. |
| D24 | **Two awarded bands** by RP percentile — labelled **Top 20%** and **Top 60%** — then the remainder with **no award**. Top-3 band removed; **top 10 ranks highlighted**; no minimum pool, ≥1 player per band. |
| D25 | The percentile pool is **RP-calibrated players**; the leaderboard lists only calibrated players. |
| D26 *(superseded — see D55/D56/D58)* | **Tournament-day flow:** open registration → one-click register → deck (parts) + one deck photo → desk check + payment → **admin accepts** (verified + paid) → **participant generates QR, admin scans → Challonge add**. |
| D28 | No payment integration. "Mark paid" is a manual admin button; the Challonge add requires the registration to be accepted. |
| D29 | The **combo list** feature is dropped; a post-tournament **summary** (including decks) is backlog. |
| D30 | The **caste/guard/border-challenge** system is **deferred** to backlog. For now, bands are computed from RP alone — no challenges. |
| D31 | Deferred to backlog: QRIS, AI part recognition, WhatsApp forward, guard/challenge matches. |
| D32 *(superseded — see D57)* | **Progressive K:** K ramps **40 → 24** across the 8-game calibration window, then holds at 24 — replacing the 40-then-24 step. Calibration never exceeds 10 games. |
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
| D47 *(gate moved again — see D58; the D39 reasoning stands)* | **The proof code is surfaced from deck submission, not from acceptance.** The desk flow needed the QR *before* the admin accepts — the scan is how the admin pulls up the deck photo and declared parts to check them and to take payment — but the code was gated on `confirmed`, so at the one moment it was needed there was nothing to scan and the admin had to hunt the username in the queue. The gate is now the deck, not the acceptance: `registered` and `cancelled` hide the code, `submitted`/`confirmed`/`added_to_bracket` show it. Nothing about D39 changes — the code is still not a secret, because the only action behind it is admin-gated and idempotent. |
| D48 | **A scan opens a page of its own: `/scan?code=…`, not the app.** Opening the scanned registration inside the home page put it under the Admin tab's season/event panel, so the admin had to scroll to reach the person standing in front of them — and on a phone the review grid stacked the *queue* above the registration, so the scroll was still there even after opening it. The desk page carries only the review, and below 880px the registration renders **before** the queue (`order: -1`). Signed out, it hands off to `/login` with the desk page as the way back, so the admin never rescans (D65; it used to route through the home page's sign-in screen); the older `?scan=` form still works and is forwarded too. The layout's inline prefetch now keys off either form, so the lookup still overlaps the bundle download. |
| D49 | **The seeded catalog is scraped from the wiki's Takara Tomy lists, and the Custom Line is a first-class composition.** The old seed was eight blades and eight bits — a token set, not the game. It is replaced with every Takara Tomy part (**R7.2**), pulled from `List_of_Beyblade_X_products_(Takara_Tomy)` plus the part category pages, keeping the Takara Tomy name (`DranSword`, not `Sword Dran`), dropping Hasbro-only releases (`AFC`/`NFC` chips, the `I` Over Blade) and the non-X Burst parts that share the `Blades` category. Bits keep their product-code abbreviation (**R7.3**). The Custom Line gets its own slots instead of being shoehorned into Blade + Ratchet + Bit: a CX bey is **Chip + Main Blade + Assist Blade**, plus an **Over Blade** only when the main blade is a **Metal Blade** (the Expand Blade), and a **Ratchet-Integrated Blade** replaces blade *and* ratchet. Two wiki fields drive this directly — `System2=Expand Blade` and `RatchetBlade`. A **Ratchet-Integrated Bit** (`Turbo`, `Operate`, from `Category:Ratchet-Integrated Bits`) is the mirror case and replaces ratchet *and* bit: it is offered in both pickers, and the form pairs the two fields (choosing it in either fills the other; changing either clears the pair), while the API accepts it in the bit slot with no `RatchetID` or with the same part repeated. Both forms reach every shape — the admin's record form shares the participant form's pickers (D49; **AC-R4.9**). The only hand-encoded rule is **ClockMirage's ratchet restriction** — the wiki records the ratchet *class* (`Category:RBT-Ratchets`) but not which blades require one (D52). |
| D50 | **A rename in the catalog is a new part, so the old name is retired rather than left behind.** The first seed shipped eight blades under their English spellings (`Dagger Dran`, `Wizard Arrow`, …); the Takara Tomy scrape renamed all eight (`DranDagger`, `WizardArrow`, …). `Seed` is additive — it inserts by type+name and never deletes or renames, on purpose, so it can never clobber an admin's work — which means a database seeded before the scrape ends up holding **both** rows, and the blade picker shows `Dagger Dran` *and* `DranDagger` side by side. Rather than weaken `Seed` into an overwriter, a separate idempotent step (**R7.4**) **disables** exactly the eight known legacy names at boot: the row survives so beys already declared against it still resolve, it just stops being offered. Handled by name, not by diffing the whole catalog, so an admin-created or admin-renamed part is never touched. |
| D51 | **A part may not appear twice in a deck.** The wiki's Glossary defines a 3on3 battle as "three Beyblades with **different parts**", and the BX-08 3on3 Deck Set ships three beys that share none (HellsScythe 3-80B, WizardArrow 4-60N, KnightShield 4-80T) — so the deck, not the single bey, is the unit of uniqueness. Enforced across every slot of every bey in a registration (`ErrPartRepeated`, **AC-R4.10**); a ratchet-integrated bit counts as one part so filling both its slots never self-collides, and the admin's edit path skips the bey being edited so re-saving it is not a collision with itself. The form hides parts the deck already uses, so the rule is rarely hit by typing; the API is the authority. |
| D52 | **"Simple Type Ratchet" is a joint class, not a suffix.** The request called ClockMirage's ratchets "X-X5, not X-X0"; the wiki names the actual thing — the **Simple Type Ratchet** (Hasbro "RBT-Ratchet"), which "use[s] an O-type joint that snaps onto the Blade, rather than the standard Ratchet joints that rotate to click into place", and files them under `Category:RBT-Ratchets`. That category is a fixed set of five — `3-85`, `4-55`, `7-55`, `9-65`, `M-85` — which all happen to end in 5, but the class is keyed by joint, so it is stored as the explicit set (**R4.5**/**AC-R4.7**) rather than a `HasSuffix(name, "5")` test that would silently accept a future non-RBT "…5" ratchet. Which blade needs one (ClockMirage, stock `ClockMirage 9-65B`) is not on the wiki and stays hand-encoded. |
| D53 | **The club kit's dark green `#003333` and khaki `#F0E1C3` enter the palette (extends D42), used the way the jersey uses them: green as chrome, khaki as a flat panel with green ink on it, white for the marks.** The kit is a dark green field with ivory side panels and a white badge/wordmark trimmed in white piping, so the app mirrors that distribution rather than sprinkling the colours as accents. **Dark green is the ground and the chrome:** `--bg` is the kit green (and the `theme-color` meta with it), because ivory panels on pure black read as bright cards floating in a void — the app felt dark — whereas the jersey is a green field carrying ivory shapes. The sticky topbar carries `--chrome`, painted on a viewport-wide `::before` rather than the bar itself — `.app` is a 1040px column, so tinting the 1072px bar made the chrome a green slab floating mid-screen (the near-black glass it replaced had hidden that); its bottom edge is a white hairline, the kit's piping. **Khaki is a surface:** `.panel--cream` (an ivory panel with `--on-khaki` ink), `.card` and `.auth-card` all carry it, so the leaderboard, the event cards, the deck forms and the admin review/matches panels are all cream. It works by **inverting the design tokens** on the surface — `--surface*`, `--border*`, `--fg`/`--muted`/`--faint` and the lime/ok/danger families all re-point to a light scheme, plus `color-scheme: light` for native controls — so every child surface and label flips at once instead of needing per-component overrides (the payoff of D45). Only the states the tokens cannot reach are patched by hand (the literal rgba hovers on ghost buttons, inputs and board rows, the shimmer bands, and the alert inks and status pills, whose per-instance `--dot` colours would otherwise be light-on-light). **White carries the marks:** `--mark` for the brand tag, white piping under the chrome. Cream never appears as a free-standing button (a cream `.btn--khaki` was tried and dropped — on the kit cream is a shape, not an accent), and the page-foot green wash was dropped too. Tokens live in `frontend/app/globals.css`; no component carries a hex. |
| D54 | **The leaderboard is public at its own URL; everything else is login-only.** *(The URL is the site root `/` — see D63.)* The board moves to `/leaderboard` as a page in its own right, reachable without an account, and profiles, match history and avatar uploads sit behind the login (D40 extended). The split is what the flow review asked for: the thing worth sharing with a stranger is the standings, and the thing worth protecting is the person — their history, their photo, their registration. Nothing about `GET /api/leaderboard` changes (it was already public); what changes is that the board is no longer *only* the homepage. |
| D55 | **The desk confirm carries a mark: `Verified` or `Arriving Late`.** The request: "admin might be able to verify without physically being there, so can you add two buttons? first one is verified on the table, and the other is verified 'nyusul'". Both buttons mean *verified* — the difference is whether the player is at the table — so both record *paid + verified* **and both add the player to the Challonge bracket**, which is how the bracket fills as the desk clears people. The mark is a field on the registration (`checkin_mark`), not a status: the statuses stay D7's `confirmed` → `added_to_bracket`. It is **upgradeable** — re-scanning a late player's QR and pressing **Verified** flips the mark, which is how the late list empties — and the queue both **flags** the not-yet-arrived and **filters** to exactly them, so "who has not turned up yet" is one tap rather than a scan down a list. *(The label is the one the club asked for; "Verified" and "Arriving Late" replace the transliterated "nyusul" the request offered.)* |
| D56 | **Challonge is addressed through the club's community, and the admin owns the bracket.** The community-scoped probe settled the thing that had blocked R6: a community tournament is only reachable at `/communities/<permalink>/tournaments/…` (`Beytenzorg`), and the plain `/tournaments/{id}` 404s — addressing, not permission. Two consequences, both of them the request's own flow ("admin creates challonge as Beytenzorg … using challonge url as reference of the bracket"): the app **no longer auto-creates tournaments** (the admin builds the bracket the club actually runs and links it, which also removes the unverified question of whether the API can create *inside* a community), and a desk verification **pushes the player in as their app username**, storing the returned participant id — which is what keeps D37's authoritative id link intact, since the existing brackets hold display names ("Wafiat"), not usernames. **No Challonge username is collected anywhere.** Config: `CHALLONGE_COMMUNITY` (blank → a clear retryable error). |
| D57 | **RP is replayed newest-match-first, inside one event, at a constant K=24.** The request: "reverse how the points are counted, from finals, to group stage, last to first match … you can even normalize the K factor", with "only each event, not whole season". So the season is a fold **of events in date order**, and inside each event the **top cut is folded before the group stage**, each stage in **descending `suggested_play_order`** — the final first, the first group round last. Challonge restarts `suggested_play_order` at every stage (a top-cut final can carry play order 2 while the group stage still numbers into the twenties), so each match stores its **stage** and the replay compares that first; a re-sync refreshes the stage and play order on a row recorded before they were stored without ever counting the result twice. The point is that a group win should be credited against the opponent the bracket actually produced: a player who beat someone who went deep is measured against that player's finishing rating, not against the flat 1200 everyone held on the morning. The progressive K ramp (D32) is **retired** — one K, every game — which also removes the last reason the engine needed to know *when* a game was played. No randomness anywhere: the same bracket always yields the same numbers, which is what makes the rebuild (D59) safe to re-run. The **match history reads in that same order, newest match first** — events by their own date, latest first (two events on the same day stay grouped in the fold's own event-id order, reversed), inside an event the **top cut before the group stage**, and inside a stage the bracket's play order descending (the final before the first group round) — and dates every row with the **event's date**, not the moment a sync happened to insert it; sorting by insert time listed a whole event in sync order and made the ±RP column read out of sequence. Each row carries its **stage**, so the page can label a match as **Group stage** or **Top cut**. |
| D58 | **The deck is optional.** The request: "combo input and photo deck become optional … players are not required to input their deck, but if they still wish so, they can". So parts and the deck photo are offered, never demanded: a registration is complete without them, the desk still verifies it, and the admin's own part/photograph actions (D49) remain for a player who declares nothing. The knock-on is the gate D47 set: the **proof code can no longer be gated on deck submission**, because a player who declines a deck would have no QR to show — the desk QR is surfaced from **registration** instead, which is what the desk flow needed all along (the scan opens the check, and the deck is only the thing being checked). |
| D59 | **The leaderboard is a snapshot of a rebuild, never a live computation.** Two layers, both aimed at the load the request worried about ("it might be laggy if there's 100-ish people fetching"): the season's `player_ratings` are **derived** — `Rebuild(season)` replays the stored matches (D57) and rewrites them, so nothing recomputes on a read — and the read itself is **memoized per season** behind an `ETag` + `Cache-Control`. The board therefore moves at exactly one moment: when a **finished** bracket is synced (R10). Between tournaments a hundred refreshes cost one query, and the cost of the replay itself is trivial at this scale (a 27-player bracket is ~150 matches; a season is a few thousand steps). The rebuild also stores each match's **±RP**, which is what makes the history view's "how many points they won/lost" a read rather than a replay. |
| D60 | **Abuse is bounded by limits, by an admin switch, and by the fact that a dummy account cannot do anything.** The worry was concrete — "people who call the api just to make dummy emails … hard to remove if they don't even play" — and the structural answer comes first: RP only moves through a **synced bracket**, and only an admin adds anyone to a bracket, so a spam account has no way to appear on the leaderboard at all (it never calibrates, R7). On top of that: **per-IP rate limits** on register/login/reset (`429` + `Retry-After`, the one place a bot actually hammers), an **admin disable** that blocks sign-in and re-registration while leaving the account's registrations and matches intact (deleting would break the bracket id link and the history), guarded by the same rule as demotion — the **last admin cannot be disabled** — and an **activity column + never-played filter** in the admin user list so the cleanup is a click. Email verification is deliberately not the mechanism: with no mail service (D44) it would cost a domain we do not have. The honest limits: an already-issued 24h token keeps working until it expires, because checking a revoke list on every request would put a database round trip in front of every call (the D46 discipline) — the switch stops sign-in and registration, not the token; and the counted IP is the last entry of `X-Forwarded-For`, which the Next proxy forwards, so the limit assumes the app is reached through that proxy rather than directly. |
| D61 | **Profiles and match history are the login-only half of the app, and the avatar is the one public image.** The request listed what a profile holds — "matches history (different page/tab), profile image, win%, current rank points (calibrating or number), number of matches played" — and the history's four columns: "who the player was fighting, how many points they won/lost, from which event was it and the date". RP renders as a number only once calibrated (R7) and as *calibrating* with the games still needed before that. The **avatar** is empty by default and uploaded like a deck photo (same sniffing/size rules, replacing any previous one); it is served **without a token** because the public leaderboard renders it — and that is the deliberate asymmetry with the deck photo, which stays owner-or-admin: an avatar is a nickname-level identity, the deck is the player's actual kit. |
| D62 | **Every QR is labelled with the name it stands for.** The request: "dont forget to put the players username below/above the qr code to make sure the correct player is verifying". A code alone is not a desk check: the admin has to see *who* they are about to verify on the same card they scan, so the **player's desk QR carries their username above or below it** (R3.2) and the **event's join QR carries the event's name** (R2.4), and the desk page heads the registration it resolved to with that username (R5.5) — a mis-scanned code is then obvious *before* either button is pressed, while the code itself stays the identifier it is (D39). |
| D63 | **The board is the site root, one navbar reaches everything else, avatars are public, and nothing but the board is public.** Then, asked the three questions the page inventory raised: "i was hoping for / to be leaderboard, and thered be navbar for navigation to other urls. avatars are public. only the leaderboard is public, everythong ele need login." So the board is served at **`/`** (with `/leaderboard` kept as a redirect, so a link already written down still resolves), a **navbar** carries navigation — for a signed-out visitor it offers the board and signing in and nothing else, and the signed-in entries (events, my registrations, profile, admin) appear as the session allows. The event list is therefore **login-only** (R2.3), and the one page a stranger may still open is an event's **join link** (R2.4), because that is the page a WhatsApp link has to land on. **Avatars are public** (R11.3): the board draws them, so the image is served without a token and the empty placeholder stands in when there is none. |
| D64 | **A profile reads the board instead of recomputing it, and a match's ±RP is the difference between the two RP numbers the player was shown.** The request was the profile and its history ("matches history, profile image, win%, current rank points (calibrating or number), number of matches played" / "who they were fighting, how many points they won/lost, which event, the date"), and the design question it forced was where a profile's numbers come from. Answer: nowhere of its own. `internal/profile` composes the account, the avatar, the **standings board** (rank, band, RP — so the card and the leaderboard cannot disagree, D25) and the **±RP already stored on the match row**; nothing is replayed per page view (D59). The delta is stored as **`DisplayRating(after) − DisplayRating(before)`** — the difference of the two integers the player actually sees — which is what makes AC-R11.2's "±RP summing to the change in their RP" true rather than approximately true; it is `NULL` for a guest side (D34) and for any match recorded before the column existed, and the client draws a dash rather than a zero. **An uncalibrated profile shows no RP at all** (R11.5), and the avatar is held to the same rule as a deck photo through the one shared sniffer (`internal/media`), stored in its own `user_avatars` table (the `registration_photos` pattern, D17/D18) and served **publicly** with `404` when absent (R11.3). Every leaderboard row now carries the same `avatar_url` (R9.3), empty for a player with none, so the public board and the profile point at one image. |
| D65 | **Every screen behind the login wall is a URL, and the navbar is the only chrome.** The signed-in app was one page holding three screens as tabs, with its own sticky top bar — a second navigation sitting under the navbar D63 had just introduced, on a page whose address could not name the screen you were looking at (and a "Change password" button with nowhere else to live). So each screen is its own URL now: `/events` (the season to join), `/me/registrations` (the desk cards), `/admin` (seasons, events and the bracket→RP buttons) and a new `/account` (who you are signed in as, the password form the old top bar held, and where a temporary password is replaced, R1.7); the admin account list lives at `/admin/accounts` (D66), and any player's card and **full** match history are `/players/<id>` and `/players/<id>/matches` (R11.2). Each page renders the shared navbar and one panel from `components/{events,registrations,admin}.tsx`; the page loads the data, the panel performs the actions, so a panel no longer takes a `tab` prop or a `refresh` shared with two other screens. Two smaller consequences: a 401 anywhere now signs the session out through `lib/session` — the guard forwards to `/login` with the page as the way back — instead of a bespoke handler copy-pasted per page, and `/admin` sends a participant who types the URL to their own profile, since the API refuses them anyway (R1.5) and only the failed page is saved. The status labels, the date and price formatters and the two CSS-variable helpers moved to `lib/ui.ts`, which the QR cards now share instead of spelling the same nine statuses a second way. |
| D66 | **The account switchboard is its own page, not a grid column.** The admin grid belongs to the season and event forms; the account list was its third column, ~420px wide even on a 2000px window, and a name, its counts and three action buttons cannot share that. The buttons kept their full width, squeezed the name column to a few characters and ran off the card — on a desktop as much as on a phone, which is why hiding the wrap behind a `max-width` media query did not fix it. The list moved to **`/admin/accounts`** (linked from `/admin`, admin-only like every tool, and a participant who types the URL is sent to their profile), and the row now wraps against **its own container width** with `.user-who` taking the free space and yielding a whole line to the buttons. The admin page keeps the two forms and a **Manage accounts** link. |
| D67 | **A 0–0 is a no-show, and a sync is one batch.** The admin reported two things about the first real bracket: the sync answered **503**, and scoreless 0–0 matches were being counted as wins. The 503 was the shape of the work, not Challonge: a 119-match event did one season check, one lookup and one insert per match across London→Singapore, then stamped 119 ±RP rows one statement at a time — minutes of roundtrips behind a 60-second proxy. The sync now collects the bracket's inputs, writes them in **one store batch** (`RecordMatches`, `INSERT … ON CONFLICT (source, external_id) DO UPDATE SET stage, play_order, played_at`, `xmax = 0` counting the new rows), and the rebuild's two writes are pipelined the same way. The Challonge adapter also retries a transient **429/5xx** on its reads (300ms, then 600ms) — never on a write, where a retry could add a participant twice. Together those turn the 503 into a request that finishes. The 0–0 matches were no-shows Challonge still marks with a `winner_id` so the bracket can advance: **a scoreless/tied result is left out of RP entirely** — no match row, no game, no draw in either record, and no winner's check in the match list. A **played** result against a guest or an early leaver still counts; only the scoreless result is ignored. A row an older rule had rated is **deleted** on re-sync (by source + external id) and the following rebuild removes its RP, so the same button repairs the board. The sync also stores **`played_at`** (Challonge `timestamps.updated_at`), and inside a stage the rebuild and the history order by it — the last match played first, exactly the order the admin asked to see the graph drawn in — with play order as the fallback for rows without a timestamp. The result remains idempotent: a re-sync never counts a match twice and only refreshes bracket-owned fields (R10.2/R10.4). |
| D68 | **The deck is collapsed by default, because it is optional and reads as a chore.** The participant card spelled out "0/3 beys declared · deck photo missing" and put the deck form and upload straight under the desk QR. The admin's feedback was that this confuses players: nothing in the flow requires a deck (D58), but the card made an empty one look unfinished, and the QR — the one thing a player must show — was buried under it. The card now leads with the desk QR and puts the whole deck system (count, photo, declared beys and the parts form) behind a **"Deck details (optional)"** toggle, with a plain line saying filling it in is not required and the QR works without it. No API or validation changes: the same rules (R4, D49, D51) apply once a player opens it. |
| D69 | **Five rated matches is enough to be ranked.** The calibration gate was 8 games because a tournament yields at least 8 — but 8 also meant a player who had played most of a tournament stayed invisible on the board for its whole second half. The request lowers the minimum to **5**: `CalibrationGames = 5`, so a player appears on the leaderboard after five rated matches. The gate is still only a **visibility gate** (D57): K stays constant at 24, the season still starts at 1200, and nothing about the arithmetic changed — only how many games someone needs before their RP is shown. The eight-game tournament expectation (R6) is unchanged, so one event still clears the gate with room to spare, and a 0–0 no-show no longer counts toward the five (R10.4). |
| D70 | **A win's margin scales its RP swing, but only halfway.** The request pointed at the finish types behind a Beyblade X score — spin +1, over/burst +2, extreme +3, first to 4 (a sixth point is possible) — and asked whether the RP swing should track the final margin: a 4–3 is nearly a draw and should move less, while 4–0/5–0/6–0 is a rout, and "max difference is 4 and min difference is 1". So each match stores both sides' round totals (`a_points` / `b_points`, parsed from the bracket's `"4 - 3"` score in player order) and every delta is multiplied by `c = 1 − 0.5 · (1 − min(diff, 4)/4)` — 0.625× for 4–3, 0.75× for 4–2, 0.875× for 4–1, full K for 4–0 and above. The weight is **0.5, not 1**: at full weight a 4–3 win is worth a quarter of a rout, which is a bigger signal than one round of Beyblade deserves — a five-match record of close wins could rank below a three-match record of blowouts — so halfway keeps a decisive game recognizably decisive while letting the scoreboard shade the number. Both sides take the **same** coefficient, so the pair stays zero-sum (R8.5), guests included. A row with no stored score uses `c = 1`, exactly the old arithmetic, so the change only moves seasons that are re-synced after it lands. The totals are also what the history prints — the player's own rounds first, so a 4–3 win and the same match's 3–4 loss read correctly on either profile (R11.2). The coefficient is a constant in `internal/rating` (`MarginWeight`, `MarginCap`), tunable without touching the fold. |
| D71 | **The how-to-play guide is public, because it is the door.** D63 said only the board is public; that rule protects *data*, and a guide holds none — its whole job is to tell a stranger how to join before they have an account, so hiding it behind the login wall would answer the question only after it was no longer needed. `/how-to` is therefore the **second public page**: the same navbar and dark-glass language as the board, six numbered steps in tournament-day order (account, event, desk QR, matches, Rank Points, profile), and a quick-answers panel for the things new players actually ask — hidden RP before five games, a missing 0–0 no-show, the optional deck, password recovery, the bands. Every step links to the real screen it describes. Nothing player-specific is rendered, so the public surface still shows no one’s numbers. |

**Superseded/updated by the above:** D32 (progressive K) → D57; D26 (tournament-day flow) → D55/D56/D58; D19's auto-create half → D56; D47's gate → D58; D63's "only the board is public" → D71 (the guide carries no player data). Everything else is unchanged.

---

## 11b. Raised with this revision, not yet decided

*(So they are not implemented as if they were settled.)*

Nothing is open here. **Q1** — whether the avatar may be public — was settled the
same day: **yes, avatars are public** (D63), because the board draws them.

---

## 12. Roadmap

| Phase | Scope | Status |
|---|---|---|
| **RP engine** | Pure Elo engine — curve, constant K=24, floor, calibration as a visibility gate, guests (R8) | **done** (`internal/rating`) — the ramp is retired (D57) |
| **Standings** | Rank Points storage (per season), rated-match recording, band assignment, `GET /api/leaderboard` (R9) | **done** (`internal/standings`) — ratings are a derived cache rebuilt from the matches table (R9.5/D59) |
| **Homepage / leaderboard** | The public board — bands, top 10, own row highlighted (D20/D54) | **done** — the board **is** the homepage (`/`, with `/leaderboard` redirecting to it), memoized with an `ETag` (R9.6/D59) under the one navbar (D63) |
| **Core loop** | Auth, seasons/events, open registration, optional deck, admin accept, QR scan → Challonge add (R1–R7) | **done** — the desk is one verified/paid action that pushes the player into the linked bracket |
| **Results sync** | Challonge's finished matches → RP, admin-triggered + idempotent (R10) | **done** (`internal/ratingsync`) — records the bracket's matches in one batch with their stage, play order and recorded time, leaves scoreless 0–0s unrated (and deletes any older row), then rebuilds the season; an unfinished bracket is refused (R10.1/R10.4/D57/D67) |
| **Desk marks** | **Verified / Arriving Late** on the desk buttons, the username carried with the QR, the late list and filter (R5, D55/D62) | **done** — the desk press carries the mark (`checkin_mark`), the same press pushes the player into the linked bracket, `?mark=arriving_late` is the chase list, and every QR is headed by the username it stands for |
| **Community Challonge** | `CHALLONGE_COMMUNITY`, admin-linked brackets, username push, no auto-create (R6, D56) | **done** — every call is community-scoped, an event with no link is `ErrNoBracket` (409), and a verified player is pushed in by app username |
| **Reverse-order RP** | Per-event newest-match-first fold by recorded time, constant K, refuse an unfinished bracket, rebuild + stored ±RP (R9.5/R10, D57/D59) | **done** — `Rebuild(season)` replays the season's stored matches into ±RP, and only a finished bracket moved the board (AC-R10.2 pins A 1201 / B 1199) |
| **Margin-weighted RP** | A game's point margin scales its swing, capped at four rounds, zero-sum for the pair (R8.7, D70) | **done** — both sides' round totals are stored from the bracket score (and printed in the history), `Rebuild` applies `MarginCoefficient`, and a re-sync backfills rows recorded before the columns existed |
| **Optional deck** | Parts + photo optional; proof code gated on registration (R4/D58/D68) | **done** — no bey count and no photo gate the desk, the QR is on the card from registration onward (D47's gate retired), and the whole deck system now sits behind a "Deck details (optional)" toggle (D68) |
| **Join link/QR** | Event join code, `/join/<code>`, public resolver, an event-labelled QR (R2.4/D62) | **done** — the code is minted at event creation (unique, backfilled for older events), `GET /api/join/{code}` resolves it with no token, and `/join/<code>` is the public door that carries the code through sign-in |
| **How-to-play guide** | A public walkthrough from signup to Rank Points (R12, D71) | **done** — `/how-to`, linked beside the board for signed-in and signed-out visitors |
| **Profiles & history** | Avatar, win %, RP-or-calibrating, match history with ±RP (R11, D61/D64) | **done** — `internal/profile` and the pages at `/me`, `/me/matches`, `/players/<id>`, `/players/<id>/matches` (another player's full history) |
| **App URLs** | The signed-in screens as real URLs — events, my registrations, admin, accounts, account — under the one navbar (R2.3/R5/R1.7, D63/D65/D66) | **done** — `/events`, `/me/registrations`, `/admin`, `/admin/accounts`, `/account` |
| **Abuse controls** | Per-IP rate limits, admin disable, never-played filter (R1.8, D60) | **done** — `internal/ratelimit` bounds register/login/reset per IP (`429` + `Retry-After`), an admin can switch an account off without deleting a thing it did, and the account list carries games/registrations with a never-played filter |
| **Backlog** | Caste/guard & challenge matches, tournament summary, QRIS, AI part recognition, WhatsApp forward | later |

---

## 13. Open questions

1. **[open]** WhatsApp forward (§9.2): recipient/number, template copy, consent — resolved when credentials exist.

*Closed:* which pages are public — **only the board**, which is the site root `/`, with `/leaderboard` redirecting to it, a navbar between the URLs, and an event's join link the one other thing a stranger may open (D63); whether the avatar may be served without a token — **yes, avatars are public**, the board draws them (D63/Q1); whether the points are computed over the whole season or per event — **per event**, folded newest-match-first (D57); whether the K factor should ramp — **no, one constant 24** (D57); whether a half-played bracket may be synced — **no, it is refused** (R10.1/D57); where the desk verification's two buttons lead — **both add the player to the bracket**, differing only in the mark (D55); what the app needs from Challonge — **nothing but a linked community bracket and the participant push**, never a Challonge username (D56); whether the deck is required — **no, it is optional** and the proof code moves to registration (D58); whether a QR can stay a bare code — **no, every QR carries the name it stands for**, the event's on the join card and the player's on the desk card (D62); how the public board stays cheap under ~100 viewers — **it is a rebuild snapshot, memoized and ETagged** (D59); how spam accounts are handled — **rate limits + an admin disable + a never-played filter, with the calibration gate making them inert** (D60); the leaderboard pool — **RP-calibrated players** only, no separate window (D24/D25/R9.3); the QR lifetime — need not be single-use (D39); the proof code's visibility gate — **deck submission**, not acceptance (D47, itself superseded by D58); where a scan lands — **its own `/scan` page**, not the app (D48); the `is_rated` gate (D36); match history visibility — **login-only** (D40); the deck lock — **dropped** (D41); the Beyblade X catalog seed list — **scraped from the wiki's Takara Tomy lists** (R7.2/D49); ratchet-integrated bits — **their own part type, offered in both pickers with the fields paired** (R4.5/AC-R4.8/D49); whether an admin can hand-enter a CX bey — **yes, the admin record form now shares the participant pickers** (AC-R4.9/D49); whether a part may repeat within a deck — **no, a 3on3 deck is three beys with different parts** (R4.10/AC-R4.10/D51); what "simple ratchet" means — **the wiki's Simple Type Ratchet (RBT), a fixed set of five** (AC-R4.7/D52); the duplicate English blade names left by the pre-scrape seed — **the legacy spellings are retired at boot** (R7.4/AC-R7.4/D50).
