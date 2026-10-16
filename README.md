# Beytenzorg — Registration, Bey Check-in & Rating System

Community platform for **Beyblade X** at Beytenzorg: a public season leaderboard, event registration + deck check-in, and Challonge bracket integration.

## How to use it

[`HOWTO.md`](HOWTO.md) — a one-page guide for players and admins (what to do on tournament day, and where the buttons are).

## Spec

[`SPEC.md`](SPEC.md) — the single specification (purpose, the tournament-day flow, requirements R1–R11 with acceptance criteria, and the decision log D1–D65). Development follows **Spec-Driven Development**: each requirement (R*) has acceptance criteria (AC-*) that are turned into tests before implementation.

[`PAGES.md`](PAGES.md) — the page inventory for the design team: every route, who may open it, what is on it and the states it has to survive.

## Stack

- **Backend:** Go REST API (`backend/`)
- **Frontend:** Next.js (React) responsive web app (`frontend/`)
- **DB:** PostgreSQL
- **Integrations:** Challonge (brackets), WhatsApp (photo record), later QRIS + AI part recognition
- **Deploy:** Vercel (frontend) + Neon (Postgres) + a free API host — [`infra/DEPLOY_FREE.md`](infra/DEPLOY_FREE.md) for Render, [`infra/DEPLOY_NORTHFLANK.md`](infra/DEPLOY_NORTHFLANK.md) for Northflank (always-on, so no cold starts). The earlier Azure Container Apps path (`infra/deploy.sh`) is retained but blocked by the disabled subscription.

## Repo layout

```
SPEC.md                  # the spec (source of truth)
PAGES.md                 # page inventory for the design team
HOWTO.md                 # player/admin guide
backend/                 # Go API
frontend/                # Next.js app + brand assets (public/btz-badge*.png)
.github/workflows/       # CI/CD
```

## Development

Backend (Go 1.22+):

```
cd backend && go test ./... && go run ./cmd/api    # needs DATABASE_URL, or run with the in-memory store
```

Frontend (Node 20+):

```
cd frontend && npm install && npm run dev          # http://localhost:3000
```

Copy [`.env.example`](.env.example) to `infra/.env` and fill in the values; it is
gitignored and never committed.
