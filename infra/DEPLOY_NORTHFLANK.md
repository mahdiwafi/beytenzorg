# Swap the API to Northflank (free, always-on)

**Why:** Render's free plan sleeps after ~15 minutes idle, so the first request
after a quiet spell pays a 30–60s cold start — and it will do that on tournament
day, exactly when people are refreshing brackets. Northflank's **Sandbox** tier
is free and, in their own words on <https://northflank.com/pricing>:

> Always-on-compute – **no sleeping** :) · 2× free services · 1× free database · 2× free cron jobs

They also verify rather than charge the card: *"when you enter a card we only
verify the card."*

This is a **backend-only** change. The frontend stays on Vercel; the database
stays on Neon (see below for the alternative). `backend/Dockerfile` is used
as-is — no code changes.

> After this, the uptime pinger becomes unnecessary, and
> `maxDuration = 60` on the Next proxy is just a harmless safety net.

---

## 1. Create the service

1. Sign up at <https://northflank.com>, add a card for verification (no charge).
2. **Create project** — name it `beytenzorg`, region **Asia East** (closest to
   Indonesia; Northflank's regions are US West/Central/East, EU West, Asia East).
3. Link your GitHub account and grant it access to `mahdiwafi/beytenzorg`.
4. **Create service → Build from a Git repository** → pick the repo, branch `main`.
   - **Build type:** Dockerfile
   - **Build context:** `/backend`
   - **Dockerfile path:** `/backend/Dockerfile`

   > Both paths are relative to the repo root, and Dockerfile commands stay
   > relative to the build context. Since `backend/Dockerfile` sits inside the
   > `/backend` context, its `COPY . .` behaves exactly as it does on Render or
   > Azure — the monorepo layout needs no special handling.

5. **Ports:** add `8080`, protocol **HTTP**, mark it **public** (this is the
   port `backend/Dockerfile` exposes).
6. **Health check:** path `/healthz`, port `8080` (matches
   `mux.HandleFunc("GET /healthz", ...)` in `backend/internal/api/server.go`).
7. **Environment variables** (runtime, not build):

   | Key | Value |
   |---|---|
   | `DATABASE_URL` | your Neon **direct** connection string (`sslmode=require`) |
   | `TOKEN_SECRET` | same value as `infra/.env` |
   | `CHALLONGE_API_KEY` | same value as `infra/.env` |
   | `CHALLONGE_COMMUNITY` | the club's community permalink (`Beytenzorg`, D56) — every Challonge call is scoped to it |

   **Do not set `PORT`.** Northflank injects its own and
   `cmd/api/main.go` reads it via `envOr("PORT", "8080")`.

## 2. Verify

```bash
curl -fsS https://<your-service>.northflank.app/healthz

# the R6.6 read path needs Postgres + auth + Challonge, so it exercises everything
curl -fsS https://<your-service>.northflank.app/api/events
```

Then point the frontend at it and re-check through the proxy:

```bash
# Vercel → Settings → Environment Variables → BACKEND_INTERNAL_URL
curl -fsS https://<your-app>.vercel.app/api/events
```

Because the Next proxy reads `BACKEND_INTERNAL_URL` **per request**, changing
the Render URL to the Northflank URL needs no rebuild.

## 3. Where the database lives

- **Keep Neon (recommended to start).** Nothing changes but the `DATABASE_URL`
  consumer. Neon free does not pause the way Supabase's does, and it is already
  holding your data.
- **Or consolidate onto Northflank's free database addon.** Create a Postgres
  addon, link its connection details into a secret group aliased to
  `DATABASE_URL`, and migrate the data yourself:
  ```bash
  pg_dump "$NEON_URL" --no-owner --no-privileges > beytenzorg.sql
  psql "$NORTHFLANK_URL" -f beytenzorg.sql
  ```
  Confirm the free addon's engine and size in the UI before committing — I could
  not verify the Sandbox tier's per-service CPU/RAM caps or the addon's storage
  from their public pages.

## 4. Rollback

Delete the service. Nothing else is touched: `render.yaml` still defines the
Render path, `infra/deploy.sh` still defines the Azure path, and all three read
the same three env vars. Switching back is a `BACKEND_INTERNAL_URL` change.

---

## Infrastructure as code (optional, later)

Northflank supports **templates** — the spec is JSON with
`apiVersion: "v1.2"` and a `spec` object holding a workflow of nodes
(`Project`, then a service node carrying `buildSettings.dockerfile.dockerFilePath`,
plus an optional `Addon` node for Postgres).

Don't hand-write it. Build the service once in the UI, then use Northflank's
**template export** to get the canonical spec for your project, and commit that
if you want GitOps. (The shape above is verified from their docs; the exact
per-node property set is best taken from an export.)
