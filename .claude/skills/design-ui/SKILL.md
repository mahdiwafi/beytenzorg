---
name: design-ui
description: Prototype Beytenzorg UI and UX in frontend/design, then port approved screens into the Next.js app. Use for screen design, redesigns, mockups, visual reviews, and design-system work.
---

# Beytenzorg UI/UX workflow

## Sources of truth

Read `SPEC.md` and `PAGES.md` before changing a flow. The prototype may explore
layout; it must not invent product behaviour. If behaviour changes, update
`SPEC.md` first and `PAGES.md` alongside it.

## Sandbox

Design lives in `frontend/design/` as plain HTML/CSS:

- `index.html` — clickable gallery of every screen
- `btz-ui.css` — shared tokens/components for the auth screens
- one `.html` file per screen
- `README.md` — run instructions and the DeepSeek prompt

Run it from `frontend/`:

```bash
npm run design
```

Then open http://localhost:4173. This folder is not part of the Next.js build
and is not shipped.

## Rules

1. Plain HTML + CSS. No React, no build step, no new dependencies.
2. One screen per file; reuse `btz-ui.css` rather than inventing a second
   palette. The leaderboard currently keeps its CSS inline; keep that local
   unless folding it into the shared kit is the task.
3. Fake data only. Never call the API, never put a token or secret in a
   prototype.
4. Design against the real tokens in `frontend/app/globals.css`.
5. Keep the design folder untracked unless the user explicitly asks to track
   it. Do not sweep it into unrelated commits.

## DeepSeek

DeepSeek can edit the same plain files. Give it `SPEC.md`, the relevant
`PAGES.md` section, and the one screen file; instruct it to return the complete
file. The reusable prompt is in `frontend/design/README.md`.

## Porting an approved screen

- Match layout and states in the real component under `frontend/components/`.
- Use the existing classes/tokens in `frontend/app/globals.css`.
- Check narrow phone widths.
- Update `PAGES.md` if the structure changed; `SPEC.md` first if behaviour or
  API shape changed.
- Run `cd frontend && npx tsc --noEmit && npm run lint`.
- Run `cd backend && go test ./...` when the change touches anything outside
  the frontend.

## Existing app surfaces

- Player card / deck: `frontend/components/bey.tsx`
- Admin desk queue: `frontend/components/bey.tsx` (`AdminReview`)
- Profile: `frontend/components/profile.tsx`
- Board: `frontend/components/board.tsx`
- Auth: `frontend/components/auth.tsx`
- Shared CSS: `frontend/app/globals.css`
