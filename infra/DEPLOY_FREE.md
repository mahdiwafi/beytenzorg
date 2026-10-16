# Free-tier deploy: Vercel + Neon + Render

Replaces the Azure Container Apps deploy (`infra/deploy.sh`) with a stack that
has a **genuinely free, no-credit-card tier**:

| Piece | Host | Plan | Card? | Notes |
|---|---|---|---|---|
| Frontend (Next.js) | Vercel | Hobby | No | Non-commercial use only |
| Database (Postgres) | Neon | Free | No | 0.5 GB storage; scales to zero |
| Backend (Go API) | Render | Free | No | Sleeps after ~15 min idle |

The API host is the one slot with a better option: **Northflank's free tier is
always-on**. Everything else here is identical between the two —
see [`DEPLOY_NORTHFLANK.md`](DEPLOY_NORTHFLANK.md).

```
browser ──▶ Vercel (Next.js)
              │  /api/* proxied at request time by
              │  frontend/app/api/[...path]/route.ts
              └─▶ Render (Go API) ──▶ Neon (Postgres)
```

The proxy reads `BACKEND_INTERNAL_URL` on **every request**, so the Render URL is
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
2. **Create project**. Pick a region close to your Render region (Singapore
   pairs well with Render's `singapore`).
3. In **Connection string**, copy the **direct** endpoint — the host *without*
   `-pooler` in it:

   ```
   postgresql://USER:PASSWORD@ep-xxx.ap-southeast-1.aws.neon.tech/neondb?sslmode=require
   ```

   > Use the direct host, not the pooled one: the API uses **pgx** with prepared
   > statements, which do not survive PgBouncer transaction pooling. A single
   > Render instance does not need pooling anyway.

4. No schema work required. The backend runs its schema migration and catalog
   seed (`catalog.Seed`) on every boot, and both are idempotent.

---

## 2. Render (Go API)

> **Want no cold starts?** Northflank's free tier is always-on — same
> `backend/Dockerfile`, no code changes. See
> [`DEPLOY_NORTHFLANK.md`](DEPLOY_NORTHFLANK.md). The two are interchangeable:
> both consume the same three env vars, so you can start here and switch later
> by changing `BACKEND_INTERNAL_URL`.

1. Sign up at <https://render.com> with GitHub — **no card** for the free plan.
2. **New → Blueprint**, pick `mahdiwafi/beytenzorg`. Render reads
   [`render.yaml`](../render.yaml) from the repo root and proposes the
   `beytenzorg-api` Docker service.
   - No Blueprint? Use **New → Web Service**, language **Docker**, Dockerfile
     path `backend/Dockerfile`, Docker context `backend`, health check `/healthz`,
     region Singapore, instance type **Free**.
3. When prompted, fill the three `sync: false` secrets: `DATABASE_URL` (Neon
   string from step 1), `TOKEN_SECRET`, `CHALLONGE_API_KEY`. Add
   `CHALLONGE_COMMUNITY` as the club's permalink (`Beytenzorg`) — without it
   every Challonge call fails fast (D56).
   - **Do not set `PORT`** — Render injects it and `cmd/api/main.go` reads it.
4. Deploy, then confirm the health check:

   ```bash
   curl -fsS https://<your-service>.onrender.com/healthz
   ```

   Sanity-check the API is really talking to Neon: the first boot logs
   `using postgres persistence`, and registering a user then restarting the
   service should still let you log in.

---

## 3. Vercel (frontend)

1. Sign up at <https://vercel.com> with GitHub — **no card** (Hobby).
2. **Add New → Project**, import `mahdiwafi/beytenzorg`.
3. Set **Root Directory → `frontend`** (critical: this is a monorepo; without it
   Vercel will try to build the repo root and fail).
4. Add an environment variable:
   - `BACKEND_INTERNAL_URL` = `https://<your-service>.onrender.com`
5. Deploy. Vercel auto-detects Next.js; no `vercel.json` is needed.

---

## 4. Verify end to end

```bash
# API directly
curl -fsS https://<service>.onrender.com/api/events

# Through the Vercel proxy (should return the same JSON)
curl -fsS https://<app>.vercel.app/api/events
```

Then in the UI: register an account, create a season + event, and (with
`CHALLONGE_API_KEY` set) run **Sync to bracket** followed by **View matches** —
the R6.6 path exercises Postgres, the auth token, and Challonge in one go.

---

## 5. Keep the API awake (only if you stay on Render)

*Skip this entirely if you deployed the API on Northflank — it is always-on.*

Render's free plan spins a service down after ~15 minutes without traffic;
the next request pays a 30–60s cold start. The Vercel proxy is configured with
`maxDuration = 60` so it *waits* instead of timing out, but the user still
stares at a spinner.

Ping `/healthz` every 10 minutes from a free external monitor:

- <https://uptimerobot.com> — free, 5-minute interval, no card
- <https://cron-job.org> — free, no card

> Don't use a GitHub Actions `schedule` for this on a private repo: GitHub bills
> a whole minute per run, so a 10-minute cron burns ~4,300 of your 2,000 free
> monthly minutes. (Scheduled workflows also auto-disable after 60 days of repo
> inactivity.)

---

## 6. Migrating existing data (optional)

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

## 7. Known limits to design around

| Limit | Impact |
|---|---|
| Vercel Hobby is **non-commercial** | Fine for a community league; revisit before charging money (QRIS) |
| Render free sleeps, 750 h/month | Covered by the step-5 pinger |
| Neon free scales to zero | First query after idle adds ~0.5s |
| Free tiers have no SLA/backups | `pg_dump` the Neon DB to object storage now and then |

---

## Rollback

Nothing here touches the Azure resources, and `infra/deploy.sh` is unchanged.
If the Azure subscription is reactivated you can redeploy there whenever — the
app reads the same three env vars (`DATABASE_URL`, `TOKEN_SECRET`,
`CHALLONGE_API_KEY`) plus `CHALLONGE_COMMUNITY` and `PORT`.
