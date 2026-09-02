# Resume here (Azure deployment)

Status: **deployed & verified** — R2–R5 all live: register + login; seasons/events/registration/proof lifecycle; participant bey photo+parts upload; admin review queue with confirm/retake/capture; WhatsApp mock record on confirm; catalog seeded (24 parts). End-to-end verified through the frontend proxy (register → upload → admin queue/detail → confirm → proof code revealed). Verification test rows were cleaned from the DB afterwards. Frontend proxies `/api` at **runtime** via `frontend/app/api/[...path]/route.ts` (reads `BACKEND_INTERNAL_URL` per request) — Next's `next.config rewrites` are baked at build, so do NOT reintroduce them.

## D17 — G-format (deck_size) feature (new since last deploy)
Status: **deployed & live-verified** — created a 3G event, uploaded 2 beys → confirm 422 with "3G … found 2" message, 3rd bey → confirm 200, 4th upload → 422 deck full. Test rows cleaned from Postgres. Existing events (already live) got `deck_size=1` via the boot-time ALTER.


- Events carry `deck_size` = the format G-count (1G = 1 bey·3 parts, 3G = 3 beys·9 parts, …). Default **1** on create; presets 1/3/4/5G in the admin form. PATCH `deck_size:0` = keep existing.
- Participants must register **exactly `deck_size` beys**: uploading past capacity → `422 ErrDeckFull`; admin confirm with an incomplete deck → `422 ErrBeyCountMismatch`. Admin can capture remaining slots, never overflow. UI shows `n/deck_size` progress everywhere (participant card, admin queue + detail, confirm button disables until the deck is full).
- DB: existing `events` tables get the new column via `ALTER TABLE events ADD COLUMN IF NOT EXISTS deck_size BIGINT NOT NULL DEFAULT 1` in `ensureSchema` (runs on boot) — old events become 1G automatically.
- Tests: `internal/checkin/deck_test.go`, `internal/events/service_test.go` (deck), `internal/api/r2r3_test.go` + `internal/api/r4r5_test.go` HTTP deck flow.

## R4/R5 UI (current code)
- `components/bey.tsx` — participant `ParticipantBeyCard` (photo + Blade/Ratchet/Bit selects, remove own bey), admin `AdminReview` queue (open event card → "Review registrations", per-participant photo+parts, capture-from-device, retake note, confirm), `PhotoImg` auth'd image loader. Wired into `app/page.tsx` (My registrations + Admin tab).

## R4/R5 backend summary (commit after 748c0ad/aa8feb5/c40e694)
- `internal/domain/checkin.go` — `BeyPart`, `Bey`, `BeySource`, errors.
- `internal/catalog` — seeded Beyblade X parts (Seed is idempotent; main seeds on boot).
- `internal/checkin` — Service: SubmitBey (→`submitted`), ListOwnBeys/DeleteOwnBey, BeyPhoto (owner/admin only), EventQueue + AdminDetail, Confirm (WhatsApp forward, never blocks), Retake, CaptureBey; Sender interface (Recorder/failSender test doubles; default logs).
- Store: parts + beys tables (photo `BYTEA`), `GetUserByID`, `ListRegistrationsByEvent` in memory + Postgres.
- API routes: participant `POST|GET /api/registrations/{id}/beys`, `DELETE .../beys/{beyID}`, `GET /api/beys/{id}/photo`; catalog `GET /api/catalog`, admin `POST /api/admin/parts`; admin `GET /api/admin/events/{id}/registrations`, `GET /api/admin/registrations/{id}`, `POST .../{id}/confirm|retake|capture`.
- Photos: sniffed magic bytes (png/jpeg/gif/webp ≤5MB), stored in Postgres; proof code shows to participant only once `confirmed`.
- Admin confirm button does not yet exist in the UI — that's the current build target.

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
