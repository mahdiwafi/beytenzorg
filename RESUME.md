# Resume here (Azure deployment)

## ⚠️ Azure subscription DISABLED (2026-09-05) — apps offline, deploys blocked
The only subscription, **`a4c87869-a274-414a-bc07-89173dd85a3c` ("Azure subscription 1")**, is **`Disabled` / read-only** (free-trial credit spent or trial ended). Effects observed: `az acr login --expose-token` → `ReadOnlyDisabledSubscription`; ACR push → `Registry is not ready` / 403; the Container Apps became **unreachable** (api + frontend both fail to connect). Read-only `az` calls (e.g. `az acr show`, `az containerapp show`) still succeed, which is why the state looks "Succeeded" while nothing can be written.
- **Do NOT run `./infra/deploy.sh` while disabled** — it *deletes then recreates* the container apps, and those writes will fail mid-way (risk of a half-deleted deployment).
- **Fix:** Azure portal → **Subscriptions → select it → Reactivate** / upgrade to **Pay-As-You-Go** (free trials usually require the upgrade once credit is exhausted), or raise the spending limit. The resources persist and should come back once re-enabled.
- **Then resume the pending deploy** (see below): rebuild/push the frontend image and re-run `./infra/deploy.sh`.
- **Pending, committed to GitHub but NOT deployed:** `69fe0b9` — matches view collapsed to **one highlight colour** (lime) + **one mark** (a ✓ for the winner). It builds clean locally (`tsc` + `next build`) and the amd64 image was built, but the ACR push failed. The **last successfully deployed** frontend is `31ecc8b` (the WIN/you chips version); the last successfully deployed backend is `c45495c` (R6.6 view-all-matches, live-verified).

## R6.6 — "View all matches" on an event (latest, deployed & live-verified)
Status: **deployed & live-verified** — from an event card, any signed-in user can now open **all matches** of the event's bracket: every round of the **group stage** and the **double-elimination top cut**, pulled from Challonge **fully paginated** (page until a short page — so none are silently dropped, the ELO under-count root cause is fixed by construction), with each side **resolved to a player name**, scores, and winner. Verified end-to-end on Azure against a real **complete two-stage bracket** (Challonge tournament `18459076`, `https://challonge.com/qx1w962h`, 4 players all in group `8803046`, `complete`): linked a scratch DB event to it, then `GET /api/events/{id}/matches` (deployed API, minted HS256 token) → **HTTP 200**, `bracket_url`, **`group_total: 6`** (C(4,2) round-robin), **`bracket_total: 5`** (DE top cut), **`matches: 11`** returned. Cross-checked every row against the raw Challonge payload: all 6 group matches carry player names/scores/winners; all 5 DE matches correctly recover their two players from `points_by_participant` (Challonge drops the player1/player2 relationships on **completed** DE matches — the exact quirk the fallback exists for) with the right winner labels (e.g. `ramaBGF 4 - 1 Wafiat`, `beytenzorg_admin 2 - 4 Wafiat`). UI: a **"View matches"** toggle on each event card that has a bracket link (public Events list **and** admin "All events"), opening a panel grouped **Group stage → Final stage**, winner bolded with a ✓, pending/open rows labelled by state, empty/no-bracket states handled. Scratch event row deleted from Postgres; throwaway bracket `18459497` deleted (204); pre-existing bracket left untouched. (Note: a fresh two-stage bracket was created for this check, but Challonge v2.1 exposes no `start` action — `POST /tournaments/{id}/start` returns 404 — so group RR matches can only be generated on the site/UI; reused the already-complete `qx1w962h` for the real-data check instead.)

- **AC-R6.6 read model:** `GET /api/events/{id}/matches` (auth, role-independent — match results are public tournament data) → `{event, bracket_url|null, group_total, bracket_total, matches[]}`. Each `match` = `{id, stage: "group"|"bracket", round, identifier, state, scores, player1{id,name}|null, player2{id,name}|null, winner: ""|"player1"|"player2"}`. No bracket linked → 200 with `bracket_url:null`, empty list; Challonge down → clear **502**; unknown event → 404.
- **Backend:** `bracket.Service.ListEventMatches` — resolves the bracket (stored `challonge_tournament_id`, else resolves once from the event's `challonge_url` slug), then lists **participants + every match** from Challonge v2.1 (`challongePerPage = 250`, loop until a short page). Group-stage total = Σ per-group `n(n−1)/2` from participants' `group_id`s (players keep their group id into the top cut); since Challonge creates the whole RR schedule before the DE bracket, the flat list is group-first → first `groupMatchTotal` matches are `stage:"group"`, the rest `"bracket"`. `playerOf` resolves a side to a name from the participant map (`?` only if unknown); `winnerLabel` maps `winner_id` → `player1`/`player2`.
- **Frontend:** `api.ts` `eventMatches(token, eventId)` + `EventMatchesResult`/`MatchRow` types; `page.tsx` `EventsPanel` now takes the token and both it and the admin `AdminPanel` cards expose **View matches**, opening the shared `EventMatchesPanel` (full width under the grid) with stage-grouped rows. Each row highlights the **winner** (green name + filled `WIN` chip, loser dimmed) and marks the **signed-in user's own matches** with a `you` chip (matches the player name to `account.username`), with a small WIN/you legend above the lists.
- Tests: `service_test.go` (classification/empty/no-bracket/Challonge-down), `challonge_test.go` (ListParticipants + ListMatches **paging until a short page** = 252 matches from a 250+2 server; relationships + `points_by_participant` fallback), `r6_test.go` (HTTP 200 with names/stage/winner, 401 unauthenticated, 404 unknown event), SPEC R6.6/AC-R6.6 + AC-R6.7. Backend suite, vet, gofmt and frontend `tsc` + `next build` all green.

## Two-stage bracket + frontend theme pass (deployed & live-verified)
Status: **deployed & live-verified** — the auto-created bracket now matches real Beytenzorg events: Challonge's **two-stage format** (round-robin **group stage** → **double-elimination** top cut). Verified end-to-end against the live Azure DB + real Challonge: open 1G event (no bracket) → registered + full deck → admin confirm → **event-card sync → HTTP 200**, `created_bracket:true`, `added:1`, bracket `https://challonge.com/7h4vdxu4` (Challonge tournament `18459399`). Cross-checked on Challonge v2.1: `tournament_type "double elimination"`, `group_stage_enabled true`, `group_stage_options {stage_type "round robin", group_size 6, participant_count_to_advance_per_group 4, rr_iterations 1, ranked_by "points scored"}`, `double_elimination_options.split_participants true`, `match_options.consolation_matches_target_rank 3`, `grand_finals_modifier` blank (default = losers-winner must beat winners-winner twice, 1–2 grand finals). Participant added (`303808708`) + stored `added_to_bracket`. Throwaway bracket deleted (204) + all throwaway DB rows cleaned. Also shipped a brand pass: token-driven always-dark theme referencing the @beytenzorg IG palette (electric indigo `#5b6cff` + acid lime `#c6de45`, `--font-geist-sans` wired, X brand mark). Frontend/admin copy now says "Challonge bracket (groups → double elim)" instead of "Stage 1 (Round Robin)".

## Deployed status snapshot (R2–R5 + R6 baseline)
Status: **deployed & verified** — register + login; seasons/events/registration/proof lifecycle; participant **declares each bey's parts + uploads ONE photo of the whole deck** (D18); admin review queue with confirm/retake/record-parts/capture-deck-photo; WhatsApp mock record on confirm (single deck photo forwarded); catalog seeded. End-to-end verified live (see D18). **R6 Challonge add & auto-create is deployed & live-verified** (see the R6 section below) — the real adapter targets **Challonge v2.1 (JSON:API)**, authenticated with the classic **`CHALLONGE_API_KEY`** via the documented `Authorization-Type: v1` headers (v1 itself is deprecated; v2 OAuth client-credentials needs write scopes we don't have). Frontend proxies `/api` at **runtime** via `frontend/app/api/[...path]/route.ts` (reads `BACKEND_INTERNAL_URL` per request) — Next's `next.config rewrites` are baked at build, so do NOT reintroduce them.

## D18 — one deck photo per registration (new since D17 deploy)
Status: **deployed & live-verified** — beys are now **parts-only**; a registration stores ONE photo of the whole deck (minimize storage). Verified end-to-end on Azure with a 3G event: 2 beys → confirm 422 "3G", deck-photo upload OK, confirm still 422 (2/3), 3rd bey OK, 4th bey → 422 deck full, confirm → 200 confirmed, proof code revealed, admin fetches the deck photo (image/png), non-owner → 404. All verification rows cleaned from Postgres.

- D18 model: `Bey` = Blade+Ratchet+Bit (no photo/ContentType). Deck photo lives per registration in a new `registration_photos` table (PG) / `regPhotoByID` (memory). Uploading it (participant `POST /deck-photo`) or capturing it (admin `POST /admin/.../deck-photo`) flips `registered → submitted`; **confirm requires full `deck_size` deck + deck photo** (`ErrDeckPhotoRequired` otherwise). Retake note asks for a clearer deck photo.
- API changed: bey POST is now JSON parts (`blade_id`/`ratchet_id`/`bit_id`) — no multipart per bey. Removed `GET /api/beys/{id}/photo`; added `GET /api/registrations/{id}/deck-photo` (owner/admin only). Admin `capture` split into `/admin/.../beys` (record parts) + `/admin/.../deck-photo`.
- Legacy schema fix (deployed deployments only): `beys.photo` was `NOT NULL` and `content_type` had no default — boot-time `ensureSchema` now runs `ALTER TABLE beys ALTER COLUMN photo DROP NOT NULL` and `… content_type SET DEFAULT ''` so parts-only inserts work. Both ALTERs are idempotent.
- Frontend: `ParticipantBeyCard` shows declared beys + one deck-photo upload/replace (camera capture); admin `AdminReview` shows the deck photo, per-bey part chips, "record a bey's parts myself" and "capture deck photo" forms; confirm button gated on full deck AND photo. `myBeys` returns `has_deck_photo` + `deck_photo_url`.

## R6 — Challonge add & auto-create (R6.1–R6.3; real adapter = Challonge v2.1 + api-key auth; **auto-created bracket is now the two-stage format** — see top section)
Status: **deployed & live-verified** — on Azure: open 1G event (no bracket) → participant registered, bey declared, deck photo uploaded, admin confirmed → **admin add-to-bracket → HTTP 200** with `challonge_participant_id` `303787011`, status `added_to_bracket`, and event `challonge_url` = `https://challonge.com/n0s0dist`. Cross-checked on Challonge v2.1 (api-key auth): tournament `18458393` "R6 Verify Cup · Stage 1 (Round Robin)", round robin, `pending`, participants_count 1 with that exact participant id, `active`, `private:false`. Throwaway bracket deleted (DELETE 204) + all throwaway DB rows cleaned from Postgres. **Later update (see top): the auto-create now sends Challonge's two-stage body** (round-robin groups → double-elim top cut) and was re-verified live end-to-end. Remaining roadmap: final-stage seeding + the ELO pipeline across both stages.

- **Design (D19):** "add to bracket" is an explicit admin action, **not** auto-fired on confirm — a Challonge outage never blocks confirmation. POST `/api/admin/registrations/{id}/add-to-bracket` adds a `confirmed` registration to the event's **two-stage Challonge bracket** by **username + email**, stores the Challonge **participant id**, and sets status → `added_to_bracket` (AC-R6.1). No bracket yet → the system **auto-creates one** in the **two-stage format** (groups → double elim, registration `closed`) and stores its **tournament id + URL** on the event (AC-R6.2). Existing event links (no stored id) are **resolved** once from the URL slug. Challonge failures → clear **502** and the registration stays `confirmed`/retryable (AC-R6.3).
- **New `internal/bracket` package** (mirrors the WhatsApp D8 adapter pattern): `bracket.API` interface (`CreateTournament`/`ResolveTournament`/`AddParticipant`) + a real HTTP client (`internal/bracket/challonge.go`, base `https://api.challonge.com/v2.1`). **v2.1 is JSON:API** and is the supported (non-deprecated) API; auth is the documented **"old v1 key" alternative**: headers `Authorization-Type: v1` + `Authorization: <CHALLONGE_API_KEY>`, `Content-Type: application/vnd.api+json`, `Accept: application/json` — no OAuth flow, acts as the account owner (exactly what a server-to-server Beytenzorg integration needs). Verified live end-to-end against v2.1: create (`POST /tournaments`, round robin, closed signup; url omitted → Challonge auto-generates a unique slug; `round_robin_options` iterations 1 / ranking "match wins" required for round robin), add participant (`POST /tournaments/{id}/participants` — **name only**: sending an email makes v2.1 create a pending *invitation*, not an active bracket player), resolve by slug (`GET /tournaments/{idOrSlug}`), delete → all 2xx/204. Why not pure v1: v1 is deprecated and at risk of removal; why not v2 OAuth: our app's client-credentials token was read-only scoped and rejected even for reads, and the proper flow needs interactive auth + write scopes + approval. With no `CHALLONGE_API_KEY` the add action fails fast with a clear error — it never fakes an add. Wire-format tests (`challonge_test.go`, httptest) lock the v2.1 headers + `data/attributes` bodies.
- DB: `events.challonge_tournament_id` + `registrations.challonge_participant_id` (both `TEXT NOT NULL DEFAULT ''`; idempotent boot-time `ALTER`s in `ensureSchema`). Event edits preserve the bracket id; changing the Challonge link clears it for re-resolution.
- API route (admin): `POST /api/admin/registrations/{id}/add-to-bracket` → `{registration:{id,status,challonge_participant_id}, message}`. HTTP mapping: `ErrNotConfirmed`→422, `ErrAlreadyInBracket`→409, `ErrChallonge`→502.
- Frontend: `AdminReview` shows a green bracket box on `confirmed` with **"＋ Add to Challonge bracket"** (and a note that a two-stage one — groups → double elim — is auto-created on first add); on `added_to_bracket` it shows "✓ In the Challonge bracket" + a link to the bracket. Also removed the disabled **"Need N more bey(s)"** confirm-button variant (per user request) — the confirm button now only appears once the deck is confirmable (full `deck_size` beys AND deck photo); non-actionable guidance stays as text.
- **Event-card action (R6.5):** each admin **"All events" card** has **"Create bracket + add confirmed"** → `POST /api/admin/events/{id}/sync-to-bracket`: auto-creates the two-stage bracket when the event has none, then adds **every `confirmed` participant** (only confirmed, idempotent — already `added_to_bracket` are skipped). Response `{bracket_url, created_bracket, added, already_added, not_confirmed, failures[], message}`. Per-registration Challonge failures stay confirmed and are listed so the admin can just re-run; a total failure (Challonge down) is a clear 502. Card then shows the **Challonge bracket ↗** link.
- Tests: `internal/bracket/service_test.go` (AC-R6.1/6.2/6.3 + not-confirmed/already-added guards), `internal/bracket/challonge_test.go` (wire format + error envelope + unconfigured-key), `internal/api/r6_test.go` (HTTP AC-R6.1/6.2/6.3 + non-admin 403 + before-confirm 422). All backend + frontend checks green.

## D17 — G-format (deck_size) feature (deployed earlier)
Status: **deployed & live-verified** — created a 3G event, uploaded 2 beys → confirm 422 with "3G … found 2" message, 3rd bey → confirm 200, 4th upload → 422 deck full. Test rows cleaned from Postgres. Existing events (already live) got `deck_size=1` via the boot-time ALTER. (D18 superseded per-bey photos; `beys.photo`/`content_type` columns remain but are unused.)


- Events carry `deck_size` = the format G-count (1G = 1 bey·3 parts, 3G = 3 beys·9 parts, …). Default **1** on create; presets 1/3/4/5G in the admin form. PATCH `deck_size:0` = keep existing.
- Participants must register **exactly `deck_size` beys**: uploading past capacity → `422 ErrDeckFull`; admin confirm with an incomplete deck → `422 ErrBeyCountMismatch`. Admin can capture remaining slots, never overflow. UI shows `n/deck_size` progress everywhere (participant card, admin queue + detail, confirm button disables until the deck is full).
- DB: existing `events` tables get the new column via `ALTER TABLE events ADD COLUMN IF NOT EXISTS deck_size BIGINT NOT NULL DEFAULT 1` in `ensureSchema` (runs on boot) — old events become 1G automatically.
- Tests: `internal/checkin/deck_test.go`, `internal/events/service_test.go` (deck), `internal/api/r2r3_test.go` + `internal/api/r4r5_test.go` HTTP deck flow.

## R4/R5 UI (pre-D18 snapshot — see D18 above for the current deck-photo UI)
- `components/bey.tsx` — participant `ParticipantBeyCard` (declared parts + deck-photo upload/replace), admin `AdminReview` queue (deck photo, per-bey parts, record-parts + capture-deck forms, retake, confirm), `PhotoImg` auth'd image loader. Wired into `app/page.tsx` (My registrations + Admin tab).

## R4/R5 backend summary (pre-D18 snapshot — see D18 above for current routes)
- `internal/domain/checkin.go` — `BeyPart`, `Bey` (parts-only since D18), `BeySource`, errors.
- `internal/catalog` — seeded Beyblade X parts (Seed is idempotent; main seeds on boot).
- `internal/checkin` — Service: SubmitBey/AdminBey (parts, →`submitted`), ListOwnBeys/DeleteOwnBey, UploadDeckPhoto/DeckPhoto/AdminDeckPhoto, OwnDeckPhotoStatus, EventQueue + AdminDetail, Confirm (needs full deck + deck photo; WhatsApp forward, never blocks), Retake; Sender interface (Recorder/failSender test doubles; default logs).
- Store: parts + beys (parts-only insert; legacy photo `BYTEA` columns unused) + `registration_photos` tables; `GetUserByID`, `ListRegistrationsByEvent` in memory + Postgres.
- API routes: participant `POST|GET /api/registrations/{id}/beys`, `DELETE .../beys/{beyID}`, `POST|GET /api/registrations/{id}/deck-photo`; catalog `GET /api/catalog`, admin `POST /api/admin/parts`; admin `GET /api/admin/events/{id}/registrations`, `GET /api/admin/registrations/{id}`, `POST .../{id}/confirm|retake`, `POST .../{id}/beys` (record parts), `POST .../{id}/deck-photo` (capture).
- Photos: deck photo sniffed magic bytes (png/jpeg/gif/webp ≤5MB), stored once per registration in Postgres; proof code shows to participant only once `confirmed`.

## What exists in Azure (all ready)
- Resource group `beytenzorg-rg` (canadacentral)
- Postgres Flexible Server `beytenzorg-db` + database `beytenzorg`
- ACR `beytenzorgacr` with **amd64** images `beytenzorg-api:latest` and `beytenzorg-frontend:latest`
- Log Analytics workspace `beytenzorg-logs`
- Reusing the existing Container Apps env `asset-tracker-env` (region limit: 1 env/region)

## Resume steps (from repo root)
1. Re-login to Azure (token may have expired):
   ```
   set -a; source infra/.env; set +a
   az login --service-principal -u "$AZURE_CLIENT_ID" -p "$AZURE_CLIENT_SECRET" --tenant "$AZURE_TENANT_ID"
   ```
2. Deploy both apps:
   ```
   ./infra/deploy.sh
   ```
   It prints `API_URL` and `FRONTEND_URL` (e.g. `https://beytenzorg-frontend.<env>.canadacentral.azurecontainerapps.io`).

## If code changes were made since last image push
Rebuild + push amd64 images first, then deploy:
```
set -a; source infra/.env; set +a
echo "$ACR_PASSWORD" | docker login "$ACR_LOGIN" -u "$ACR_USER" --password-stdin
docker build --platform linux/amd64 -t "$ACR_LOGIN/beytenzorg-api:latest" ./backend
docker build --platform linux/amd64 -t "$ACR_LOGIN/beytenzorg-frontend:latest" ./frontend
docker push "$ACR_LOGIN/beytenzorg-api:latest"
docker push "$ACR_LOGIN/beytenzorg-frontend:latest"
./infra/deploy.sh
```

## Verify after deploy
- `curl <API_URL>/healthz` → `{"status":"ok"}`
- Open `FRONTEND_URL`, register the first account (becomes admin)

## Gotchas
- `infra/.env` holds secrets — it is **gitignored**, never commit it.
- Azure trial credit expires ~in 7 days (per portal) — deploy soon to use it.
