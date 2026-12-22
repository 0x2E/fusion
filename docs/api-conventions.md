# API Conventions

The HTTP contract lives in code: routes in `backend/internal/handler/handler.go` (`SetupRouter`), response shapes in `backend/internal/model/model.go`, request bodies in `backend/internal/handler/`, and the frontend client in `frontend/src/lib/api/index.ts`. This doc only records cross-cutting rules shared across endpoints. If code and this doc disagree, code wins.

## Base path and authentication

- All endpoints live under `/api`, with three exceptions: Fever (`/fever*`), Google Reader (`/accounts/ClientLogin`, `/reader/api/0/*`), and the legacy OIDC callback (`GET /oidc/callback` when OIDC is configured).
- Web auth uses a `session` cookie. `POST /api/sessions` is registered only when a password is configured; `GET /api/sessions` (validity probe) and `DELETE /api/sessions` stay registered for OIDC-only setups.
- When neither password nor OIDC is configured (anonymous mode), the auth middleware lets every request through.
- Fever and Google Reader are disabled in OIDC-only mode and stay open in anonymous mode alongside the rest of the API (see `New` in `backend/internal/handler/handler.go`).
- Web login, Fever, and Google Reader `ClientLogin` share one per-IP rate limiter (`429` with `Retry-After`).
- `GET /api/app` returns `notices` as stable string codes; clients must ignore unknown codes so backend warnings can ship ahead of frontend releases.

## Response envelopes

Compatibility APIs (Fever and Google Reader) follow their own contracts and do not use these envelopes.

- Single resource: `{"data": <object>}`
- Unpaginated lists (groups, feeds, rules): `{"data": [...], "total": n}`
- Paginated lists (items, bookmarks): `{"data": [...], "total": n, "next_cursor": <string|null>}` (`null` means no more pages)

## Cursor pagination

- Pass the previous `next_cursor` as `before` (omit on the first page).
- Cursor format is `"<unix_ts>_<id>"` (`pub_date` for items, `created_at` for bookmarks; `id` breaks ties).
- Keep the same `direction` (`asc|desc`, default `desc`) across pages; unknown `direction` returns `400`.
- Because item cursors use `pub_date`, combining `order_by=created_at` with `before` returns `400` (only the first page can use `created_at`).
- `limit` is capped at `maxListLimit` (`backend/internal/handler/item.go`).

## Errors

Standard JSON error shape: `{"error": "<message>"}`.

- `400`: invalid input
- `401`: `"unauthorized"`
- `404`: `"<resource> not found"`
- `409`: `"refresh already in progress"` (a `feed_ids` refresh overlapping another manual refresh)
- `429`: `"too many login attempts"` (with `Retry-After`)
- `500`: `"internal server error"` (details logged server-side only)

Three cases return an empty body instead: unknown routes (`404`), cross-origin write rejection (`403`), and panic recovery (`500`).

## Status codes

- `200`: responses with a body (reads, creates, updates)
- `202`: async feed refresh (`/feeds/refresh`, `/feeds/:id/refresh`), empty body
- `204`: body-less success (mark read/unread, deletes, logout, valid `GET /api/sessions`)
