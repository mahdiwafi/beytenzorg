# Beytenzorg — Registration, Bey Check-in & Rating System

Community platform for **Beyblade X** at Beytenzorg: event registration + bey check-in, Challonge bracket integration, and a season-based compressed Elo leaderboard.

## Spec

The full specification lives in [`SPEC.md`](SPEC.md). Development follows **Spec-Driven Development**: each requirement (R*) has acceptance criteria (AC-*) that are turned into tests before implementation.

## Stack

- **Backend:** Go REST API (`backend/`)
- **Frontend:** Next.js (React) responsive web app (`frontend/`)
- **DB:** PostgreSQL
- **Integrations:** Challonge (brackets), WhatsApp (photo record), later QRIS + AI part recognition
- **Deploy:** Azure (free tier) via CI/CD

## Repo layout

```
SPEC.md                  # the spec (source of truth)
backend/                 # Go API
frontend/                # Next.js app
.github/workflows/       # CI/CD
```

## Development

(Backend/frontend run instructions added as scaffolds land.)
