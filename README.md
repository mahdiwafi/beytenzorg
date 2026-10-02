# Beytenzorg — Registration, Bey Check-in & Rating System

Community platform for **Beyblade X** at Beytenzorg: event registration + bey check-in, Challonge bracket integration, and a season-based compressed Elo leaderboard.

## How to use it

[`HOWTO.md`](HOWTO.md) — a one-page guide for players and admins (what to do on tournament day, and where the buttons are).

## Spec

The current specification is [`SPEC.v2.md`](SPEC.v2.md); [`SPEC.md`](SPEC.md) is the archived Phase 0 sketch (still the home of requirements R1–R7 until they are restated in v2). Development follows **Spec-Driven Development**: each requirement (R*) has acceptance criteria (AC-*) that are turned into tests before implementation.

## Stack

- **Backend:** Go REST API (`backend/`)
- **Frontend:** Next.js (React) responsive web app (`frontend/`)
- **DB:** PostgreSQL
- **Integrations:** Challonge (brackets), WhatsApp (photo record), later QRIS + AI part recognition
- **Deploy:** Vercel (frontend) + Neon (Postgres) + a free API host — [`infra/DEPLOY_FREE.md`](infra/DEPLOY_FREE.md) for Render, [`infra/DEPLOY_NORTHFLANK.md`](infra/DEPLOY_NORTHFLANK.md) for Northflank (always-on, so no cold starts). The earlier Azure Container Apps path (`infra/deploy.sh`) is retained but blocked by the disabled subscription.

## Repo layout

```
SPEC.md                  # the spec (source of truth)
backend/                 # Go API
frontend/                # Next.js app
.github/workflows/       # CI/CD
```

## Development

(Backend/frontend run instructions added as scaffolds land.)
