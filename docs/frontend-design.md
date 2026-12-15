# Frontend Design

This doc records frontend state boundaries and intentional behaviors that could look like bugs when reading the code. Routes live in `frontend/src/routes/`, API calls in `frontend/src/lib/api/`, and query hooks in `frontend/src/queries/`.

## State boundaries

- **URL owns reading scope**: `filter`, `feedId`, `groupId` (path params) and `article` (search param) keep list context stable when opening or closing an article.
- **TanStack Query vs. Zustand**: TanStack Query owns server state; Zustand holds only transient UI state. The preferences store is the one exception: a localStorage cache synced with the server via `lib/settings-sync.ts` (non-null server values win on page load, and changes PATCH only the changed key).
- **UI primitives**: components in `src/components/ui/` come from shadcn/ui and are regenerated via CLI rather than hand-edited (see [`AGENTS.md`](../AGENTS.md)).

## Unread list: grayed rows are intentional undo, not stale UI

Marking an item read in the **unread** view keeps the row in place, grayed out, so the user can toggle it back to unread without leaving the view. Items marked read from other views commit immediately.

- Read-state mutations update cached items in place and deliberately never invalidate item list queries.
- Pinned gray rows (`frontend/src/store/article-pins.ts`) are scoped to the current list identity (filter + feed/group). Leaving the list clears pins and removes those rows without a refetch.
- Post-pull refreshes (`lib/feed-pulls.ts`) mark an active unread list stale without refetching, so grayed rows are not wiped out mid-read.
- Keyboard navigation (`j`/`k`) keeps pinned rows in the list so indices stay stable.
- Un-starring in the starred view is deliberately the opposite: immediate optimistic removal, because starring is its own undo.

## Filter rules

- **Manual backend dry run**: preview never runs while typing and never uses JS `RegExp` for matching, because the backend compiles Go RE2 and scans every stored item in scope. JS regex is used only for best-effort title highlighting with plain-text fallback.
- **Apply requires a fresh preview**: "Apply to existing articles" stays disabled until the current rule has a fresh dry-run result, so bulk updates match the count the user just saw. `drop` rules never offer apply.
- **One-shot `?scope=` link**: the rules page clears `?scope=` after reading it so refreshing the page does not open another blank rule.
