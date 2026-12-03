# Beytenzorg — page inventory

> **For the design team.** Companion to `SPEC.md`, which is the source of truth for
> behaviour; this file is the list of **screens** that spec implies — route, who may
> open it, what is on it, the states it has to survive, and what the screen is *for*.
> Where the two disagree, `SPEC.md` wins.
>
> Status tags: **[live]** built · **[split]** lives today inside one of the signed-in
> pages (`/events`, `/me/registrations`, `/admin`, `/account`) and becomes its own URL ·
> **[new]** not built yet.

> **Built so far:** the board at `/` (two toggled views — Everyone with provisional
> players marked, and the official Ranked only — plus the podium, bands, the unranked
> Calibrating list, the visitor's own line, and every row a link to its player),
> `/leaderboard` as a redirect, the three auth screens, one navbar, the profiles
> (`/me`, `/me/matches`, `/players/<id>`) and the signed-in app as four URLs —
> `/events`, `/me/registrations`, `/admin`, `/account`. The routes still marked
> **[split]** live inside one of those four; they move to their own URLs next.

---

## 0. The shape of the app

**Leaderboard-first, and public — the board *is* the site root.** `/` serves the board,
and it is the only page a stranger can see in full; `/leaderboard` redirects to it.
Everything else needs an account (D54/D63). On the day of a tournament the app
replaces the paper desk: **join QR → register → show your desk QR → the desk scans it →
one of two buttons → the player is in the Challonge bracket.**

Two constraints drive almost every layout decision:

1. **The desk (phones, daylight, one hand).** A desk staff member is standing up, holding a
   phone, with a queue in front of them. Anything the desk needs must be reachable
   with a thumb and readable in sunlight, and the *player in front of them must be
   identifiable on the card they scan* (D62).
2. **The player's phone (once, in a queue).** Registering and finding your own QR
   has to be one tap from a link someone pasted in a WhatsApp group.

### Sitemap

| Route | Screen | Access | Status |
|---|---|---|---|
| `/` | **The board** (the site root) | **public** | **[live]** |
| `/leaderboard` | → redirects to `/` | public | **[live]** |
| `/join/<code>` | Event join — the public door into registering | **public** (joining needs an account) | **[live]** |
| `/login`, `/register`, `/forgot` | Auth | public | **[live]** |
| `/events` | Event list — all open/closed events across seasons (D81) | signed-in | **[live]** |
| `/events/<id>` | Event detail + "all matches" | signed-in | **[split]** |
| `/players/<id>` | Another player's profile + history | signed-in | **[live]** |
| `/me` | My profile — card, avatar, last five, history preview | signed-in | **[live]** |
| `/me/matches` | My match history, searched and filtered | signed-in | **[live]** |
| `/me/registrations` | My events, my deck, my desk QR card | signed-in | **[live]** |
| `/me/registrations/<id>` | One registration: card, deck, retake note | signed-in | **[split]** |
| `/account` | Who you are, change password | signed-in | **[live]** |
| `/scan?code=…` | **The desk page** | desk or admin | **[live]** |
| `/admin` | Desk view for staff; seasons, events, settings for admin | staff/admin | **[live]** |
| `/admin/events/<id>` | Event workspace: queue, bracket, matches, join QR | admin | **[split]** |
| `/admin/registrations/<id>` | One registration, from the queue (same screen as `/scan`) | admin | **[split]** |
| `/admin/accounts` | Accounts: roles, rename, disable, activity | superadmin | **[split]** |
| `/admin/parts` | Parts catalog | admin | **[split]** |
| *anything else* | Not found | public | **[new]** |

Reached only by scanning or following a link, never by the tab bar: `/join/<code>`
and `/scan?code=…`.

---

## 1. `/` — The board, and the navbar

> **[live]** — `frontend/components/board.tsx`, `frontend/components/navbar.tsx`.

**What it is for:** the front door. A stranger lands *on the board itself* — no
landing page, no login wall (D63). `/leaderboard` redirects here.

- See §2 for the board's own design.
- **The navbar is the app's navigation** now that the pages have real URLs — it is the
  one piece of chrome drawn on every screen, and it must be designed for two very
  different visitors:
  - **Signed out:** the **Beytenzorg** brand, **Leaderboard** and **How to play**,
    plus **Sign in / Create account**. Nothing else — every other page is behind
    login, so the nav must not advertise doors that are locked.
  - **Signed in (D78):** **Beytenzorg** brand · **Leaderboard** · **Events** ·
    **My registrations** · **My history** · **Admin** (admins and desk staff) ·
    **How to play** at the far right · then your **avatar/name = Profile** and
    **Log out**.
  - **Both the brand and Leaderboard go to the board (`/`).** **My history**
    (`/me/matches`) sits next to My registrations. **Account settings**
    (`/account`) is not a tab — it lives as a link on your own profile, and the
    name beside Log out opens `/me`.
  - **On a phone (D79):** a burger at the far right opens a card of the
    secondary destinations — profile, My registrations, My history, Account
    settings, Admin (admins and desk staff) and Log out — while the strip stays the sections.
    The card closes on Escape, a scrim tap, or following a link.
  - **Language (D80):** an **ID / EN** pill sits at the end of the navbar,
    visible signed out and signed in. English is the default; the choice is
    remembered per browser and swaps every label and date immediately. It is
    chrome, not a section, so it never appears in the burger sheet.
- The active section has to be obvious, and on a phone the navbar is used one-handed.

*Not in the navbar, deliberately:* `/join/<code>` and `/scan?code=…` are reached by
scanning or following a link — the desk page in particular must stay chrome-free
(§9).

---

## 2. The board — `/` (public)

**What it is for:** the product. A stranger lands here and understands the season in
one screen without an account, and a player looks for their own name.

- Season name + "when it last moved" (it is a snapshot, D59 — the board changes when
  an admin syncs a finished bracket, not after every match).
- A **segmented toggle** in the header with two views (D74):
  - **Everyone** (default) — calibrated and provisional players ranked together by
    RP. Provisional rows carry a **Provisional** mark in the list and on the podium,
    so they can see where they place. Players under five games cannot be placed
    (their RP is hidden) and appear below the bands in an unranked **Calibrating**
    list with a dash and the games remaining to RP.
  - **Ranked only** — the official board: calibrated players only. Ranks, bands,
    awards and the percentile pool are the real result; provisional players do not
    occupy a place here.
- Each view: rank, **avatar** (the uploaded image for a signed-in visitor; initials
  for a signed-out one, D75), username, **RP**, **band**, **win %**; the podium's
  three slots show the same record and RP, because ranks 1–3 are not repeated in
  the bands; the **top 10** highlighted regardless of band; bands are **Top 20%**,
  **Top 60%**, Participant (no award), sized over that view's own pool.
- The header states the difference in one line ("N provisional players marked —
  placements are a preview") so nobody mistakes the Everyone placement for an award.
- The subtitle carries **How are ratings counted?**, linking to the guide's RP
  section (`/how-to#ratings`) — the same explanation is reachable from the match
  history heading.
- **A signed-in visitor also gets a season picker** beside the view toggle (D76).
  A signed-out visitor never sees it and always reads the **default** board; the
  API refuses a named season without a token, so the dropdown is not the only
  guard. The first option is **Default — <season>** (the admin's pin, or the
  date-based current season, D77); choosing another season re-renders the whole
  board for it, and Default returns to the pinned/current one. If the fetch
  fails, the board stays on the default.
- If the visitor *is* signed in: their own row highlighted, and the board becomes the
  way into their profile. The pinned own row follows the selected view, and a
  provisional player in Ranked mode still sees their RP plus the games to be ranked.
- Empty-ish state: a fresh season with nobody calibrated yet, a view with only
  provisional players ("switch to Everyone"), and the all-empty state ("nobody has
  played a rated match yet").

**Row tap →** `/players/<id>` (needs an account; a signed-out tap is the natural
place to offer one).

---

## 3. `/join/<code>?…` — Event join (public entry) **[live]**

**What it is for:** the link shared in a WhatsApp group on tournament morning.
Somebody taps it and, if they have an account, is registered in one more tap.

- The **event card**: name, date, location, **price (IDR)**, format (1G/3G/…), status.
  A priced event adds **"Paid at the desk — QR or cash."** — the app never takes the
  money, and the join page must not read as free (D89).
- Signed out → **Sign in / Create account** (then land back here and finish the join;
  never lose the code).
- Signed in and not registered → **Join this event**.
- Signed in and already registered → **"You're in"** and straight on to their own
  **desk QR card** (the point of the whole QR system).
- Registration closed / event draft / unknown code → a plain, human sentence, not an
  error code.
- After joining: the desk QR card, plus the optional deck ("declare your deck" is
  clearly optional — skipping it must feel safe, D58).

**This page is what the join QR encodes**, and the shared image prints the **event's
name with the QR** (D62).

---

## 4. Auth — `/login`, `/register`, `/forgot`

**What it is for:** getting an account in under a minute, on a phone, possibly in a
queue.

- `username` + email + password; one link between login and register. **Google
  sign-in is shelved** (D110): there is no button, and no copy on this page may
  mention Google until the feature ships — the reset note stays silent about it.
- The username field states its rule under the input and checks the **shape** as
  you type (3–20, allowed characters, start/end) — the message appears under the
  field and disappears when fixed, never as a submit-only rejection. **Taken**
  can only be answered by the server, so it is checked once on submit and its
  `409` appears under the same field (clearing when the name changes); there is
  no live availability endpoint to poll while typing.
- `/login` carries the reset link with the procedure next to it (R1.7): ask the
  admin, give only the **email on the account**, the admin knows the **username**
  and checks the request, then hands over a one-time temporary password. Nobody
  needs to remember or supply a username to ask.
- **Every refusal is written in the page's language** (R1.10/R1.11, D111/D112),
  from the API's `code` rather than its English prose — on the auth forms, the
  event list and join page, the Family card, account, admin and the desk. On
  `/login` specifically: a wrong email/password answers with one sentence naming
  the reset route above it; a disabled account says an admin must switch it back
  on; a throttled attempt says how many seconds to wait; anything else is a plain
  "could not sign in". The wrong-email and wrong-password cases are deliberately
  the **same** sentence — the form must not become a way to test whether an
  address has an account. The disabled case is the one exception, and only
  because the server reaches it after the password has already verified.
- The consequence for design: no alert may show raw API prose, and a new refusal
  needs a sentence in `lib/failure.ts` (English) plus its translation — not a
  string pasted from a curl response.
- **Every time on these screens is club time and says so** (R2.11/D114): event
  cards, the join page, registrations, history and invite expiry render in WIB
  with a **WIB** label, and the admin's event/season forms read what was typed
  as WIB — the design's "18:00 WIB" is the contract, not decoration.
- `/forgot`: request a reset. The copy must be **identical whether or not the email
  exists** (R1.7) — the designer cannot show "we sent it!" and "no such account"
  differently.
- Signed-in `/account`: change password (this is also how a temporary password from
  an admin is replaced), log out. It is also the only home of the **Family** card
  (R15/D108), so the feature never takes a main-nav slot:
  - **No family:** one short card explaining that a family lets one manager
    register for existing accounts without switching logins, with a **Create
    family** button. The copy names the manager's powers and limits before the
    button.
  - **Draft/rejected:** the computed heading **`{leader}'s Family`** /
    **`Keluarga {leader}`**, a member list with **confirmed**/**pending** chips,
    **Generate invite link** (shown raw once, with copy and a 24-hour notice),
    **Submit family for review** (disabled until at least one other member is
    confirmed), and **Cancel family** for a draft/rejected family. An admin
    rejection note is shown here.
  - **Pending review:** a read-only summary — "Waiting for an admin to review
    the family" — with members listed; inviting and resubmitting are closed.
    Every member still sees **Leave family**; a non-leader's leave waits for the
    review (`409`), while the leader's leave disbands the family and withdraws
    the request.
  - **Active:** member list, **Add member** (generates the next one-at-a-time
    link), and the pending additions list. If additions are waiting, **Submit
    family update**; once submitted, a read-only "waiting for review" state.
    Each non-leader row has **Remove** for the manager. The leader sees **Leave
    family**, which disbands the family for everyone; a member sees **Leave
    family**, which removes only their own membership. Leaving/removing is not
    offered during `update_pending`.
  - **Confirmation copy (R15.8):** a member's Leave says the manager will no
    longer be able to register for them or mark them late/at-desk, while their
    own registrations and RP stay theirs. The leader's Leave says the family
    will be disbanded, every member freed, and any pending review withdrawn.
    Remove member names the member and says they lose manager coverage.
  - No custom family name is offered: the name follows the leader's username.
- Rate-limited (R1.8): the `429` state needs copy — "too many attempts, try again in
  a minute".

---

## 4b. `/family/join/<token>` — Family invite (public entry) **[new]**

**What it is for:** the page a manager shares. It has to say *what* is being
joined and *who* is joining before the one button that changes anything.

- Signed out: the computed family name and leader username, one sentence saying
  the link expires and works once, and **Sign in / Create account** links that
  return to this invite after auth. No acceptance is possible while signed out.
- Signed in: the same family summary, then the identity sentence in the reader's
  language — **"You are signed in as @{account}. Accepting will add @{account} to
  {family}."** — then the manager's three powers and nothing else (register,
  cancel a registration the desk has not verified, mark arriving late/at the
  desk), followed by the limits stated as limits: they cannot sign in as you,
  change your password or profile, or alter match results; RP and rank are
  calculated from matches and are not editable from any family setting. The single
  **Accept invitation** button follows. The page also offers **Sign out and use
  another account**, and there is no extra wrong-account confirmation step.
- Success: "You're in {family}. {leader} still needs to submit the family for
  admin review." Then a link to `/account`.
- Invalid states each get their own copy, and none consumes the token: unknown
  (404), expired (410), already used (410), revoked (410), family under review
  or active (409), account already in a family (409), leader's own account (409).
- The raw token is never echoed into the page title or analytics; it is only the
  path segment used for the preview/accept calls.

---

## 5. `/events` — Event list (signed-in)

**What it is for:** the calendar of the season for someone with an account.

- All **open and closed** events across seasons, soonest open first then newest
  closed (D81): name, date, location, price, format, season, status badge. A priced
  event says **"Paid at the desk — QR or cash."** under the price (D89).
- Open event → **Join**; already registered → **"Registered"** + **Show desk QR**
  link to that registration's card on `/me/registrations` (D83). A **cancelled**
  registration is ignored here, so Join returns and the API reactivates the row
  with a fresh proof code (R3.1/AC-R3.2).
- For an **active family manager** only, an open event card also carries a small
  **Register family…** text link under the main action (R15.7). It opens a modal
  listing the manager and active members with checkboxes and each one's current
  state (already registered rows disabled); **Select all unregistered** is one
  tap. Submitting registers the selected members through the normal registration
  endpoint and reports per-member results. Non-managers never see the link.
- Closed/completed → read-only, link to the matches.

**Login-only** (D63). The public door into a single event is its join link —
`/join/<code>` — which opens the event card for whoever holds the link.

---

## 6. `/events/<id>` — Event detail

**What it is for:** "which tournament was that, and what happened in it?"

- The event card (as above), the **join QR** for the admin to share, the link to the
  Challonge bracket, and the player's own registration state for that event.
- **All matches** — every round of the group stage and the double-elimination top
  cut, grouped by stage, with names, scores and winner. Visible to any signed-in
  user (the results are public, the endpoint is not; D40).
- Paginated/long — the design must survive ~150 matches without becoming a wall.

---

## 7. `/players/<id>` and `/me` — Profile (+ `/me/matches`)

**What it is for:** the player's identity card in the community.

- **Avatar** (placeholder when none), username, **RP** — tagged **Provisional**
  until 15 rated games — or **calibrating — n of 5 games**, rank + band once
  calibrated, W/L/D, games played, **win %**.
- **Match history**, newest first: **opponent** (a guest's bracket name counts),
  **±RP** that match moved them, **event**, **date**. A guest opponent has no ±RP for
  their side. The heading links to **How are ratings counted?**
  (`/how-to#ratings`) so the ±RP number is explainable in one tap.
- `/me` additionally: upload/replace avatar, and the links out (all matches, my
  registrations, **account settings** — the D78 home for `/account`).
- Same component for yourself and for others; only the actions differ.

---

## 8. `/me/registrations` — My events

**What it is for:** finding *your* QR card on the day. This is the player-side twin
of the desk page.

- One card per registration: event name/date, status, deck progress (n of `deck_size`
  beys, photo yes/no), and **the desk QR with the player's username above or below
  it** (D62).
- The QR card is present **from registration**, before any deck exists (D58).
- On the **event day only**, the card offers **🕒 I'm running late** (D99). Pressing
  it sets the same Arriving Late mark the desk sees, so the desk's chase list picks
  them up before they arrive; the button is then replaced by a "you're marked
  late" note that **tells the player to contact the admin/desk so a person can
  verify it** — the mark is not automatic. The server decides the window
  (`can_mark_late`), not the UI — outside the event date the button simply is not
  there. Checking in and paying still happen at the table, where the desk marks
  them Verified.
- From **2 hours before the event starts until 3 hours after**, the card also
  offers **📍 I'm at the desk** (D107). It is a one-press arrival signal, not a
  verification: the server stores `at_desk_at` and the desk's **At desk** filter
  picks the player up without a scan. The button then becomes a "you're marked at
  the desk" note that says a person still verifies them at the table — the mark is
  not automatic and does not settle the fee. The server decides the window
  (`can_mark_at_desk`), so the button simply is not there outside it; the at-desk
  press also hides the late button.
- Optional deck: **declare/edit your deck** (only `deck_size` rows, all at once),
  upload the deck photo, and see the desk's **retake request note** when there is
  one. Once verified, the edit controls lock but the **photo stays visible** (R4.1).
- Registration states to design: `registered` → `submitted` → `confirmed` →
  `added_to_bracket`, plus `cancelled` and "retake requested".

**Family card (R15.7/D108).** An active family manager sees one extra card above
the normal per-registration cards, not a duplicate card per member:

- Heading **`{leader}'s Family`** / **`Keluarga {leader}`**, member chips and a
  compact per-event list of each active member's registration state.
- **Show QR for [member ▾]** — exactly one member QR at a time, with that
  member's username above it (D62). Switching the dropdown replaces the QR; the
  page never lays out several full-size codes at once.
- **Family actions** opens a checkbox sheet of active members and the cards'
  available actions for the current event/window: **I'm running late**,
  **I'm at the desk**, and **Cancel registration** (only pre-desk rows). The
  sheet submits one member at a time or the selected set and reports each result;
  it disappears when no action is open.
- The manager's own registration still renders as its usual card below the family
  card. A member who opens `/me/registrations` sees no family controls — only
  their own cards.

`/me/registrations/<id>` is the same thing for one registration, big enough to show
the QR at full size.

**The desk QR encodes `<origin>/scan?code=<PROOF CODE>`.** The username is the point:
the desk's eye goes QR → name → buttons.

---

## 9. `/scan?code=…` — The desk page (desk or admin) **[live, being reshaped]**

**What it is for:** the whole of tournament day. The desk's camera opens this URL;
it must answer one question — *is this the right player, and are they paid?*

- Opens on **that registration and nothing else**: no tab bar, no season/event admin
  above it, the registration first even on a narrow screen (D48). On a phone the
  screen is: **username as the heading** (D62), the deck/photo when present, then
  the buttons.
- **Two buttons, one action** — **Verified** and **Arriving Late** (D55). Both mark
  the player verified **and add them to the bracket**. The difference is the mark
  and the fee: **Verified** means they are at the table and paid; **Arriving Late**
  means they are on the way, so they enter as `<username> (OTW)` and the entry fee
  is still due when they arrive (D102). Pressing **Verified** later settles the fee
  and renames that same bracket participant back to `<username>` (D88). The app
  username never changes, so the account, RP link and board are untouched.
- **No account email for the desk** (D91): the queue and the detail show username,
  proof code and deck — never the email address. Email belongs to the superadmin
  switchboard at `/admin/accounts`.
- Deck absent → nothing is missing from check-in: the **deck photo and bey parts
  live behind `Deck details (optional)`** (D58/D97), and the Verified / Arriving
  late buttons stay exactly as prominent.
- Already **Arriving Late** → re-scanning shows the buttons again so the mark can be
  **upgraded to Verified**; re-pressing the mark they already have changes nothing
  and must not read as a failure.
- No bracket linked yet → still verifies, and says the bracket add happens at the
  next sync.
- Secondary, deck-only actions — **request retake** (note), **record/correct a
  bey's parts**, **capture the deck photo** — all live inside that optional panel,
  never above the buttons that actually check the player in.
- Signed out → sign in, then straight back to this code. Unknown code → "No
  registration matches code X" with the code shown so the desk can retype it.
- **Design for the shame states:** wrong code scanned, duplicate scan, Challonge
  down (the player is still verified — never a red "failed"), bad signal.

---

## 10. `/admin` — Seasons & events (admin), the desk's home (staff)

**What it is for:** setting up a season and a tournament day — and, for the desk,
the one page they need on the day.

- **Two views on the same route (D87).** A **desk** account (`staff`) gets only the
  event list, each row linking into the queue/scan tools, plus **Review
  registrations** and **View matches** — no status control, no sync buttons, no
  account switchboard. A **superadmin** (`admin`) sees everything below as well.
  The API enforces the same split: a staff token gets `403` from event updates and
  both syncs, so the hidden buttons are not the protection (D91).
- **Completed events are not desk work (D93).** The desk's list ends at the events
  it can still run: the API omits completed events for a staff token. An admin
  still receives them, but they stay out of the working grid until **Show
  completed (N)** is pressed; the same button hides them again. History, match
  data and registrations are not deleted.
- **Family requests (N)** (R15/D108) — admin only, one family per card. Each card
  shows the computed family name, leader, members with confirmed/active/pending
  chips, submitted time and either **Approve family** or **Reject family** (with
  a note field). There is deliberately no checkbox or "approve all" across
  families: one review action covers exactly the family in front of the admin.
  The card also carries **update** requests — only the newly added pending
  members are listed under "Adds after approval" — and approving it leaves the
  already-active members untouched. Staff do not see this panel and their token
  gets `403` from the routes.
- **No family-member approvals in the registration queue.** The desk queue stays
  about one registration and its desk check; family approval is a separate,
  admin-only unit and never turns into a per-member click in `/admin/events/<id>`.
- Create season (name, start, end); create event (season, name, date, location,
  **price**, status, **format**, optional **Challonge link**) — admin only. The
  link may be left empty and added later (R2.8/D92): the app never creates a
  tournament. An event with no link still takes registrations and desk
  verifications; its card says so, and **Sync players to bracket** is disabled
  until a URL is set.
- **Edit event** on each admin card (R2.8): name, date, price, Challonge link and
  **Leaderboard (season)**. An empty link clears it; the season can move only
  while the event has no synced results (otherwise `409`), because the results
  already belong to the old board.
- **Public board** card (D77): choose which season the leaderboard shows to
  everyone — **Automatic** (the season whose dates cover today, showing that
  season's name) or a pinned season. This is the only control that changes what
  a signed-out visitor sees first; saving it is one decision, so it needs a
  clear current state ("Automatic — 2026-1") and a saved confirmation.
- Event rows carry: status control (`draft/open/closed/completed`), the **join QR**
  and link (with a copy button — the link goes into a WhatsApp group, so copying is
  the action), the Challonge link, sync status, and a way into `/admin/events/<id>`.
- **At-a-glance sign-up counts (D94):** each card shows chips for **registered**
  (cancelled excluded), **accepted** (confirmed or added to the bracket), **in
  Challonge**, and — only when someone is still flagged — **late**. Late is a
  subset of accepted and in-Challonge can trail accepted while no bracket is
  linked, so the chips are not a sum. The counts come only from the admin/desk
  list; public event cards do not show them.
- The event-create form is long — the design needs a sane phone layout for it.
- **Manage accounts** is a link to `/admin/accounts`, shown to superadmins only.

---

## 11. `/admin/events/<id>` — Event workspace

**What it is for:** running the day, and closing it out.

- **Verification queue**: every registration with its **mark** (Verified / Arriving
  Late), a **flag** on the late-but-not-yet-arrived, and **five filters** matching
  the desk's working sets (D103/D107): **Late** (`?filter=late`, the desk's own late
  mark — the "who do we chase" list), **Late Self-Mark** (`?filter=self_late`,
  players who marked themselves and still need a verification press, D100),
  **At desk** (`?filter=at_desk`, players who pressed I'm at the desk and are still
  waiting for a verification press, ordered by arrival time), **Confirmed / in
  bracket** (`?filter=accepted`), and **Unconfirmed / registered**
  (`?filter=pending`). Each button carries a count while the unfiltered queue is
  loaded. A **search field + Search button** (`?q=`, D105) finds a player by
  username or proof code, and clears the active state chip so it searches the
  whole event. The unfiltered queue orders late players first. The
  mark may have been set by the desk **or by the player themselves on the event
  day** (D99), so the list fills before anyone reaches the desk. A self-marked
  row shows **Late Self-Mark** (pre-desk, unpaid, not in the bracket) rather than
  **Late** (the desk already verified them), and the detail says exactly that. A
  row whose player pressed **I'm at the desk** carries an **At desk** chip in both
  the queue and the detail; the chip stays after verification as a record of the
  arrival signal, while the filter keeps only those still awaiting a press (D107).
  The desk press verifies and automatically adds the player to a linked bracket;
  **Verified** also settles the fee, while a late row keeps the fee due until the
  player arrives and is marked Verified (D102); the state has no separate chip
  while Verified is the only payment button. `Sync players to bracket` is the
  catch-up for players confirmed while no bracket was linked or when Challonge
  failed (D101).
- **Bracket**: link/unlink the Challonge bracket, and the **one sync button** that
  adds every verified player; the response summarises added / already-added /
  not-verified. If a player's name is already on the bracket, the sync **adopts**
  that participant instead of failing with Challonge's "has already been taken"
  (D104), so a partial previous sync heals on the next press.
- **Results sync**: only for a **finished** bracket — a half-played bracket is
  refused with a clear reason, not a partial import.
- **Join QR** to show or share, and the counts a person running the day wants at a
  glance: registered / verified / in bracket / late.
- Tapping a queue row opens the same registration detail as the desk page
  (`/admin/registrations/<id>`), so the desk and the queue are one screen to design.

---

## 12. `/admin/accounts` — Accounts (superadmin only)

**What it is for:** fixing abuse and handing over the keys. The route is
superadmin-only (D87); a desk account that types it is sent back to `/admin`.

- The account list with **activity** per row: rated games, registrations.
- One **filter row** above the list — **All · Player · Desk · Admin · Disabled ·
  Wants reset · Never played** — one chip at a time, filtered on the server. The
  never-played chip is the one-click shortlist for a spam account.
- **Role** per row as one select: Participant / Desk / Admin. **Desk** gets the
  registration tools only (D87); the last admin can never be demoted — the control
  has to explain why it is off.
- **Rename** any account inline (D86): the same 3–20 character rules as
  registration, case-insensitive uniqueness, and the member may need to sign in
  again.
- **Disable an account**, **issue a temporary password** (shown once, with the
  "copy this now" moment designed). The temp password renders **inside that
  account's row**, full width, never at the bottom of the list — on a long list
  the admin should not have to scroll to find the one thing they just generated.
- A reset-requested flag, so the admin can see who is **waiting on a password**.
  It is a queue, not a label (D98): signing in with the password they still know,
  or changing it from Account, clears it — only people who actually need the
  admin keep the tag.

---

## 13. `/admin/parts` — Parts catalog

**What it is for:** keeping the deck pickers correct.

- Add/disable parts per slot — Blades, Ratchets, Bits, Lock Chips, Main Blades,
  Metal Blades, Over Blades, Assist Blades, Ratchet-Integrated Blades,
  Ratchet-Integrated Bits.
- Mostly a dense table with search; the important design surface is the **part
  picker** used inside the deck form (searchable, A→Z, type-ahead — a native select
  is unusable on a phone).

---

## 14. Not a page, but needs artwork

- **The join QR card** — printed or shown on a screen at the venue: event name + QR,
  large enough to scan from a meter away.
- **The player's desk QR card** — the same card at full size, **username above/below
  the code** (D62); it is looked at, not tapped.
- **Share images** for WhatsApp (event join link).
- **States to draw once, reused everywhere:** empty, loading (skeleton), error +
  retry, offline/at-the-venue, "you need an account to do this", 404.
- **The calibrating state:** `calibrating` with "n of 5 games" instead of a
  number is a first-class state; from five games the number appears with a
  **Provisional** chip until 15 rated games calibrate the player (D72). On the
  board this state is visible in the **Everyone** view, where provisional rows are
  placed and marked; **Ranked only** omits them (D74).

---

## 15. Constraints the design must respect

- **All colour, shape, depth and motion live in `frontend/app/globals.css`** (D45) —
  a design that arrives as tokens/classes there is one we can actually ship; hex
  values sprinkled in components are not.
- **Palette** is the club kit: dark green `#003333` and khaki `#F0E1C3` (D42/D53).
- **Mobile first, phone in one hand.** The desk page is the strictest case.
- **A signed-out visitor sees the board and a join link and nothing else.**
- **Avatars are login-only** (D75, reversing D63): the public board still shows a
  face, but a signed-out visitor gets the player's initials; the uploaded image is
  fetched with the session's bearer token and rendered from a blob URL. A missing
  or failed image is the same initials placeholder — never a broken-image icon.

---

## 16. Settled (was "things to settle")

1. **The avatar is login-only** — the board still draws a face, but the uploaded
   image needs a session; a signed-out visitor sees initials, and the
   empty-avatar placeholder covers a player with no image (D75).
2. **Only the board is public.** The event list is login-only; the one page a stranger
   can still open is an event's join link (`/join/<code>`), because that is where a
   shared WhatsApp link has to land (D63).
3. **`/` is the leaderboard** — not a landing page. `/leaderboard` redirects to it, and
   a **navbar** carries navigation to everything else (D63). Every screen behind the
   login wall is a URL of its own, with that navbar as the only chrome (D65).
