# Resume here (Azure deployment)

Status: **deployed & verified** — both apps running; register + login work end-to-end through the frontend proxy (201/200). Frontend proxies `/api` at **runtime** via `frontend/app/api/[...path]/route.ts` (reads `BACKEND_INTERNAL_URL` per request) — Next's `next.config rewrites` are baked at build, so do NOT reintroduce them.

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
