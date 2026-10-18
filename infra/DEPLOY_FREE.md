# Free-tier deploy: Vercel + Neon + Northflank

The stack with a **genuinely free, no-credit-card tier**:

| Piece | Host | Plan | Card? | Notes |
|---|---|---|---|---|
| Frontend (Next.js) | Vercel | Hobby | No | Non-commercial use only |
| Database (Postgres) | Neon | Free | No | 0.5 GB storage; scales to zero |
| Backend (Go API) | Northflank | Sandbox | Verified only | Always-on — no cold starts |

The API service steps live in
[`DEPLOY_NORTHFLANK.md`](DEPLOY_NORTHFLANK.md). This page covers the rest of
the stack and the end-to-end check.

```
browser ──▶ Vercel (Next.js)
              │  /api/* proxied at request time by
              │  frontend/app/api/[...path]/route.ts
              └─▶ Northflank (Go API) ──▶ Neon (Postgres)
```

The proxy reads `BACKEND_INTERNAL_URL` on **every request**, so the API URL is
a runtime value — no rebuild needed when it changes.

---

## 0. Prerequisites

Grab these from your gitignored `infra/.env` (never paste them into a chat, an
issue, or a commit):

- `TOKEN_SECRET`
- `CHALLONGE_API_KEY`
- `CHALLONGE_COMMUNITY` (the club's community permalink — `Beytenzorg`; see D56)
- (the old `DATABASE_URL` is **not** reusable — Neon issues a new one)

---

## 1. Neon (database)

1. Sign up at <https://neon.com> — email/GitHub, **no card**.
2. **Create project**. Pick a region close to the API service (Northflank's
   free regions are **US - Central** and **Europe - West (London)**).
3. In **Connection string**, copy the **direct** endpoint — the host *without*
   `-pooler` in it:

   ```
   postgresql://USER:PASSWORD@ep-xxx.ap-southeast-1.aws.neon.tech/neondb?sslmode=require
   ```

   > Use the direct host, not the pooled one: the API uses **pgx** with prepared
   > statements, which do not survive PgBouncer transaction pooling. A single
   > API instance does not need pooling anyway.

4. No schema work required. The backend runs its schema migration and catalog
   seed (`catalog.Seed`) on every boot, and both are idempotent.

---

## 2. Northflank (Go API)

Follow [`DEPLOY_NORTHFLANK.md`](DEPLOY_NORTHFLANK.md). In short:

- Dockerfile build, context `/backend`, Dockerfile `/backend/Dockerfile`.
- Public HTTP port `8080`; health check `/healthz`.
- Runtime env: `DATABASE_URL` (the Neon direct string), `TOKEN_SECRET`,
  `CHALLONGE_API_KEY` and `CHALLONGE_COMMUNITY`. **Do not set `PORT`** —
  Northflank injects it and `cmd/api/main.go` reads it.
- Confirm the service answers:

  ```bash
  curl -fsS https://<your-service>.northflank.app/healthz
  ```

---

## 3. Vercel (frontend)

1. Sign up at <https://vercel.com> with GitHub — **no card** (Hobby).
2. **Add New → Project**, import `mahdiwafi/beytenzorg`.
3. Set **Root Directory → `frontend`** (critical: this is a monorepo; without it
   Vercel will try to build the repo root and fail).
4. Add an environment variable:
   - `BACKEND_INTERNAL_URL` = `https://<your-service>.northflank.app`
5. Deploy. Vercel auto-detects Next.js; no `vercel.json` is needed.

---

## 4. Verify end to end

```bash
# API directly
curl -fsS https://<service>.northflank.app/api/events

# Through the Vercel proxy (should return the same JSON)
curl -fsS https://<app>.vercel.app/api/events
```

Then in the UI: register an account, create a season + event, and (with
`CHALLONGE_API_KEY` set) run **Sync to bracket** followed by **View matches** —
the R6.6 path exercises Postgres, the auth token, and Challonge in one go.

---

## 5. Migrating existing data (optional)

The Neon database starts empty, so the app begins with a fresh season/event
list and the seeded part catalog. If you want the Azure data, dump it **while
the old database is still reachable**:

```bash
pg_dump "$OLD_DATABASE_URL" --no-owner --no-privileges > beytenzorg.sql
psql "$NEON_DATABASE_URL" -f beytenzorg.sql
```

If the old Postgres is already gone with the disabled subscription, just start
fresh — the catalog seed means only real user/event data is lost.

---

## 6. Known limits to design around

| Limit | Impact |
|---|---|
| Vercel Hobby is **non-commercial** | Fine for a community league; revisit before charging money (QRIS) |
| Northflank Sandbox quotas | Always-on, but check the CPU/RAM cap for your service in the UI |
| Neon free scales to zero | First query after idle adds ~0.5s |
| Free tiers have no SLA/backups | `pg_dump` the Neon DB to object storage now and then |

---

## Rollback

Nothing here touches the Azure resources, and `infra/deploy.sh` is unchanged.
If the Azure subscription is reactivated you can redeploy there whenever — the
app reads the same three env vars (`DATABASE_URL`, `TOKEN_SECRET`,
`CHALLONGE_API_KEY`) plus `CHALLONGE_COMMUNITY` and `PORT`.

Moving the API to another host is a `BACKEND_INTERNAL_URL` change in Vercel; no
frontend rebuild is needed.
