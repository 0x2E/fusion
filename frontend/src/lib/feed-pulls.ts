import type { QueryClient } from "@tanstack/react-query";
import { feedAPI, type Feed } from "@/lib/api";
import { queryKeys } from "@/queries/keys";
import {
  getViewedUnreadList,
  isViewedUnreadListQuery,
} from "./viewed-unread-list";

// Manual feed mutations answer before their background pulls run (202, see
// docs/api-conventions.md), so invalidating item lists on the response caches
// pre-pull data for the whole staleTime window. A pull records
// `fetch_state.last_checked_at` on success and failure, so polling the feed
// list until every affected feed reports a new value is the completion signal.

/** How often the watcher polls the feed list while pulls are in flight. */
const PULL_POLL_INTERVAL_MS = 1_000;

/**
 * Upper bound for waiting on pulls. Each pull is bounded by the backend's
 * pull timeout (`FUSION_PULL_TIMEOUT` in `.env.example`), so a minute gives
 * refresh-all with several feeds a couple of rounds without refreshing the UI
 * indefinitely. When the cap is hit the item lists are still invalidated, so a
 * pull that outlives it shows up on the next list load instead of waiting out
 * the staleTime.
 */
const PULL_WAIT_CAP_MS = 60_000;

export type PullBaselines = ReadonlyMap<number, number>;

/**
 * Baselines of the feeds a refresh is about to pull: every non-suspended feed,
 * or only the requested IDs when refreshing a subset.
 */
export function refreshAllBaselines(
  feeds: readonly Feed[],
  feedIds?: readonly number[],
): Map<number, number> {
  const wanted = feedIds ? new Set(feedIds) : null;
  const baselines = new Map<number, number>();
  for (const feed of feeds) {
    if (feed.suspended) continue;
    if (wanted && !wanted.has(feed.id)) continue;
    baselines.set(feed.id, feed.fetch_state.last_checked_at);
  }
  return baselines;
}

/**
 * Ids of the baseline feeds whose last check still predates the pull.
 *
 * `last_checked_at` has one-second resolution, so a pull that completes in the
 * same wall-clock second as its previous check leaves the value unchanged. The
 * wait cap is the fallback for that (rare) case.
 */
export function feedsAwaitingPull(
  feeds: readonly Feed[],
  baselines: PullBaselines,
): number[] {
  return feeds
    .filter(
      (feed) => baselines.get(feed.id) === feed.fetch_state.last_checked_at,
    )
    .map((feed) => feed.id);
}

/**
 * Drops every baseline that has been observed: the feed now reports a
 * different last_checked_at, or it disappeared (deleted concurrently) and can
 * never report the pull.
 */
export function dropObservedPullFeeds(
  feeds: readonly Feed[],
  baselines: Map<number, number>,
): void {
  const awaiting = new Set(feedsAwaitingPull(feeds, baselines));
  for (const feedId of [...baselines.keys()]) {
    if (!awaiting.has(feedId)) {
      baselines.delete(feedId);
    }
  }
}

/**
 * Merges `incoming` into `target`, keeping the older check time per feed so
 * every merged request's pull has to be observed before refreshing.
 */
export function mergePullBaselines(
  target: Map<number, number>,
  incoming: PullBaselines,
): void {
  for (const [feedId, checkedAt] of incoming) {
    const existing = target.get(feedId);
    target.set(
      feedId,
      existing === undefined ? checkedAt : Math.min(existing, checkedAt),
    );
  }
}

interface PullWatch {
  baselines: Map<number, number>;
  deadline: number;
  running: boolean;
}

// One watch per query client: another mutation while pulls are in flight must
// extend the same watch instead of starting a competing poll loop.
const watches = new WeakMap<QueryClient, PullWatch>();

/** Waits for the background pulls started with `baselines`, then refreshes. */
export function watchFeedPulls(
  qc: QueryClient,
  baselines: PullBaselines,
): void {
  if (baselines.size === 0) return;

  let watch = watches.get(qc);
  if (!watch) {
    watch = { baselines: new Map(), deadline: 0, running: false };
    watches.set(qc, watch);
  }

  // Keep the older baseline per feed: both pulls must be observed before
  // refreshing.
  mergePullBaselines(watch.baselines, baselines);
  // A new request extends the window for every pending pull, including one
  // merged in while the previous watch was close to its cap.
  watch.deadline = Date.now() + PULL_WAIT_CAP_MS;
  if (watch.running) return;

  watch.running = true;
  void pollUntilPullsObserved(qc, watch);
}

/**
 * Watches the initial pulls of feeds created since `knownFeedIds` (the batch
 * response only reports counts). Feeds that already report a check finished
 * before this snapshot; if that covers all of them, the item lists are
 * refreshed right away.
 */
export async function watchCreatedFeedPulls(
  qc: QueryClient,
  knownFeedIds: ReadonlySet<number>,
): Promise<void> {
  const feeds = await fetchFreshFeeds(qc).catch(() => null);
  if (!feeds) {
    invalidateItemLists(qc);
    return;
  }

  const baselines = new Map<number, number>();
  let created = 0;
  for (const feed of feeds) {
    if (knownFeedIds.has(feed.id)) continue;
    created++;
    // A new feed starts at 0; anything else means its pull already finished.
    if (feed.fetch_state.last_checked_at === 0) {
      baselines.set(feed.id, 0);
    }
  }

  if (created > 0 && baselines.size === 0) {
    invalidateItemLists(qc);
    return;
  }
  watchFeedPulls(qc, baselines);
}

/**
 * Refreshes item lists after pulls or bulk read changes. A viewed unread list
 * is only marked stale: refetching it would drop the grayed, still-undoable
 * rows (see viewed-unread-list.ts). Other lists refetch as usual.
 */
export function invalidateItemLists(qc: QueryClient): void {
  const viewed = getViewedUnreadList();

  qc.invalidateQueries({
    queryKey: queryKeys.items.all,
    predicate: (query) => !isViewedUnreadListQuery(query.queryKey, viewed),
  });
  qc.invalidateQueries({
    queryKey: queryKeys.items.all,
    predicate: (query) => isViewedUnreadListQuery(query.queryKey, viewed),
    refetchType: "none",
  });
}

async function pollUntilPullsObserved(
  qc: QueryClient,
  watch: PullWatch,
): Promise<void> {
  try {
    while (watch.baselines.size > 0) {
      // A failed poll (including a fetch cancelled by a read-state mutation's
      // cancelQueries) carries no information: keep waiting instead of
      // concluding that the pulls finished, which would refresh the lists
      // before their new articles are stored.
      const feeds = await fetchFreshFeeds(qc).catch(() => null);
      if (feeds) {
        dropObservedPullFeeds(feeds, watch.baselines);
      }
      if (watch.baselines.size === 0) break;
      if (Date.now() >= watch.deadline) break;

      await delay(PULL_POLL_INTERVAL_MS);
    }
  } finally {
    watch.baselines.clear();
    watch.running = false;
    // Also runs after a timeout, so a pull that could not be observed still
    // refreshes the lists once instead of leaving them as-is.
    invalidateItemLists(qc);
  }
}

/**
 * Fetches the feed list from the server and writes it to the query cache, so
 * pull progress (`last_checked_at`, item counts) becomes visible in the UI.
 */
export async function fetchFreshFeeds(qc: QueryClient): Promise<Feed[]> {
  return qc.fetchQuery({
    queryKey: queryKeys.feeds.list(),
    queryFn: async () => (await feedAPI.list()).data,
    staleTime: 0,
  });
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
