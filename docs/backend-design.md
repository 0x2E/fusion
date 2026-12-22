# Backend Design

This doc records backend decisions and cross-module invariants that cannot be inferred from reading a single file. Schema lives in `backend/internal/store/migrations/`, routes in `backend/internal/handler/handler.go`, scheduling math in `backend/internal/pullpolicy/`, and config in [`.env.example`](../.env.example).

## Technology choices

- **Pure-Go SQLite (`modernc.org/sqlite`)**: keeps releases `CGO_ENABLED=0` static binaries (see `scripts.sh`).
- **Explicit SQL, no ORM**: queries stay readable and predictable, using named parameters.
- **Pure scheduling package (`pullpolicy`)**: separated from `pull` so scheduling math is tested without a store or clock.
- **Outbound HTTP (`internal/pkg/httpc`)**: all feed fetches go through one client so SSRF / private-network blocking is enforced by default.

## Data integrity

- **Bookmarks are snapshots**: `bookmarks.item_id` and `bookmarks.feed_id` are nullable with `ON DELETE SET NULL`, so saved articles survive feed and item deletions.
- **Bookmark identity**: a bookmark belongs to an item by `item_id` or an equal non-empty link; an empty link is stored as `NULL` and matches only by `item_id`, so one shared link has one bookmark across feeds while linkless articles stay independent.
- **Group deletion**: feeds are moved to the default group (`id=1`) in a transaction before deleting the group; `feeds.group_id` has `ON DELETE RESTRICT` as a DB-level safety net.

## Feed pulling

- **Per-feed interval override**: `refresh_interval_seconds` overrides `FUSION_PULL_INTERVAL`. Changing the global interval only affects feeds stored as `NULL`. Changing or clearing an override makes the feed due immediately and clears `retry_after_until`.
- **Full-content fetching is new-items-only, sequential, and guarded**: `fetch_full_content` extracts the linked article while a new item is being pulled, so stored content (and its bookmarks) already has the full text; existing rows are never refetched. Articles are fetched one at a time like Miniflux and FreshRSS: parallel requests trip origin rate limiting (Cloudflare returned 503s to cnbeta under the previous 4-way concurrency), and origin politeness matters more than batch speed. Each request is bounded by its HTTP timeout, but the batch has no deadline: a manual or initial refresh's overall `PullTimeout` must not cut a large first pull short into excerpts, matching Miniflux and FreshRSS where only per-request timeouts apply; only explicit cancellation or process shutdown stops the batch early. The extracted HTML replaces the feed content only when the page returns 200 HTML and its visible text is strictly longer than the feed content: anti-bot/error pages can parse without error, and full-text feeds usually come out shorter after extraction. Per-article failures leave the feed content in place, log a warning, and never fail the feed pull.
- **Failure updates**: failure count and `next_check_at` are updated in one transaction to avoid stale-counter races during concurrent refreshes.
- **Manual refresh**: refreshing a single feed bypasses all periodic skip checks (including `suspended`); refreshing all feeds still skips `suspended` feeds.

## Filter rules

- **New items only**: rules run before insert on newly parsed items and never rewrite stored rows.
- **Clearing HTTP validators on drop-rule changes**: editing or deleting a `drop` rule clears `ETag` and `Last-Modified` for feeds in its old scope (in the same transaction) so the next refresh fetches the full feed body and re-checks surviving items. Validators are not cleared merely because a drop rule exists.
- **Precedence**: `bookmark` beats `drop` (an explicit keep is never swallowed). Dropped items are not stored at all.
- **No apply for drop rules**: applying rules to existing articles is offered only for `read` and `bookmark`, because applying `drop` would be an irreversible bulk delete.
- **Go RE2 matching**: preview and apply scan stored items in Go because SQLite cannot evaluate RE2.
- **Group scope**: resolved at pull time, so moving a feed to another group picks up that group's rules on the next pull.

## Versioning

Any breaking change (config or default behavior, API contract, irreversible migration) must bump the minor version; see the Docker image tags note in [`README.md`](../README.md).
