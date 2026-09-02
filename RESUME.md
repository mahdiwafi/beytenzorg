# Resume here (Azure deployment)

Status: **deployed & verified** — R2–R5 all live: register + login; seasons/events/registration/proof lifecycle; participant bey photo+parts upload; admin review queue with confirm/retake/capture; WhatsApp mock record on confirm; catalog seeded (24 parts). End-to-end verified through the frontend proxy (register → upload → admin queue/detail → confirm → proof code revealed). Verification test rows were cleaned from the DB afterwards. Frontend proxies `/api` at **runtime** via `frontend/app/api/[...path]/route.ts` (reads `BACKEND_INTERNAL_URL` per request) — Next's `next.config rewrites` are baked at build, so do NOT reintroduce them.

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
