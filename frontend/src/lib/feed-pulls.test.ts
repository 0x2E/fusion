import { QueryClient, QueryObserver } from "@tanstack/react-query";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type MockInstance,
} from "vitest";
import { feedAPI, type Feed, type ListResponse } from "@/lib/api";
import { stubLocalStorage } from "@/test/storage";
import {
  dropObservedPullFeeds,
  feedsAwaitingPull,
  invalidateItemLists,
  mergePullBaselines,
  refreshAllBaselines,
  watchCreatedFeedPulls,
  watchFeedPulls,
} from "./feed-pulls";
import { setViewedUnreadList } from "./viewed-unread-list";

// itemQueries imports the preferences store, which persists to localStorage.
stubLocalStorage();
const { itemQueries } = await import("@/queries/items");
const { queryKeys } = await import("@/queries/keys");

function fetchState(overrides: Partial<Feed["fetch_state"]> = {}): Feed["fetch_state"] {
  return {
    expires_at: 0,
    last_checked_at: 0,
    next_check_at: 0,
    last_http_status: 0,
    retry_after_until: 0,
    last_success_at: 0,
    last_error_at: 0,
    consecutive_failures: 0,
    ...overrides,
  };
}

function feed(id: number, overrides: Partial<Feed> = {}): Feed {
  return {
    id,
    group_id: 1,
    name: `Feed ${id}`,
    link: `https://example.com/${id}.xml`,
    suspended: false,
    created_at: 0,
    updated_at: 0,
    fetch_state: fetchState(),
    unread_count: 0,
    item_count: 0,
    ...overrides,
  };
}

describe("refreshAllBaselines", () => {
  it("records the last check of every non-suspended feed", () => {
    const baselines = refreshAllBaselines([
      feed(1, { fetch_state: fetchState({ last_checked_at: 100 }) }),
      feed(2, {
        suspended: true,
        fetch_state: fetchState({ last_checked_at: 200 }),
      }),
      feed(3, { fetch_state: fetchState({ last_checked_at: 300 }) }),
    ]);

    expect([...baselines]).toEqual([
      [1, 100],
      [3, 300],
    ]);
  });

  it("records only the requested non-suspended feeds", () => {
    const baselines = refreshAllBaselines(
      [
        feed(1, { fetch_state: fetchState({ last_checked_at: 100 }) }),
        feed(2, {
          suspended: true,
          fetch_state: fetchState({ last_checked_at: 200 }),
        }),
        feed(3, { fetch_state: fetchState({ last_checked_at: 300 }) }),
      ],
      [1, 2, 999],
    );

    expect([...baselines]).toEqual([[1, 100]]);
  });
});

describe("feedsAwaitingPull", () => {
  const baselines = new Map([
    [1, 100],
    [2, 0],
  ]);

  it("returns the feeds that still report their pre-pull check time", () => {
    const feeds = [
      feed(1, { fetch_state: fetchState({ last_checked_at: 100 }) }),
      feed(2, { fetch_state: fetchState({ last_checked_at: 0 }) }),
    ];

    expect(feedsAwaitingPull(feeds, baselines)).toEqual([1, 2]);
  });

  it("drops feeds that were checked since the baseline", () => {
    const feeds = [
      feed(1, { fetch_state: fetchState({ last_checked_at: 101 }) }),
      feed(2, { fetch_state: fetchState({ last_checked_at: 1 }) }),
    ];

    expect(feedsAwaitingPull(feeds, baselines)).toEqual([]);
  });

  it("ignores feeds that are not part of the watched set", () => {
    const feeds = [
      feed(3, { fetch_state: fetchState({ last_checked_at: 300 }) }),
    ];

    expect(feedsAwaitingPull(feeds, baselines)).toEqual([]);
  });
});

describe("dropObservedPullFeeds", () => {
  it("keeps unobserved feeds and drops checked or deleted ones", () => {
    const baselines = new Map([
      [1, 100],
      [2, 200],
      [3, 300],
    ]);

    dropObservedPullFeeds(
      [
        feed(1, { fetch_state: fetchState({ last_checked_at: 100 }) }),
        feed(2, { fetch_state: fetchState({ last_checked_at: 201 }) }),
      ],
      baselines,
    );

    // Feed 1 is still pending, feed 2 was checked, feed 3 disappeared.
    expect([...baselines]).toEqual([[1, 100]]);
  });
});

describe("mergePullBaselines", () => {
  it("adds new feeds and keeps the older check time of feeds already watched", () => {
    const baselines = new Map([[1, 100]]);

    mergePullBaselines(baselines, new Map([[1, 300]]));
    mergePullBaselines(
      baselines,
      new Map([
        [1, 50],
        [2, 0],
      ]),
    );

    // Both pulls requested for feed 1 must be observed, so the oldest wins.
    expect([...baselines]).toEqual([
      [1, 50],
      [2, 0],
    ]);
  });
});

const listResponse = (feeds: Feed[]): ListResponse<Feed> => ({
  data: feeds,
  total: feeds.length,
});

function checked(id: number, lastCheckedAt: number): Feed {
  return feed(id, { fetch_state: fetchState({ last_checked_at: lastCheckedAt }) });
}

// The item-list refresh is two invalidations: every list that may refetch,
// then the viewed unread list, which is only marked stale.
function expectItemListsInvalidatedOnce(
  invalidate: MockInstance<QueryClient["invalidateQueries"]>,
) {
  expect(invalidate).toHaveBeenCalledTimes(2);
  expect(invalidate.mock.calls.map(([filters]) => filters?.queryKey)).toEqual([
    queryKeys.items.all,
    queryKeys.items.all,
  ]);
  expect(invalidate.mock.calls.map(([filters]) => filters?.refetchType)).toEqual(
    [undefined, "none"],
  );
}

describe("watchFeedPulls", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("does not end the watch when a poll fails", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list")
      .mockRejectedValueOnce(new Error("fetch cancelled"))
      .mockResolvedValueOnce(listResponse([checked(1, 100)]))
      .mockRejectedValueOnce(new Error("fetch cancelled"))
      .mockResolvedValueOnce(listResponse([checked(1, 101)]));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    // Polls at 0s (fails), 1s (still pending), 2s (fails): none of them says
    // the pull finished, so the lists must not be refreshed yet.
    await vi.advanceTimersByTimeAsync(2_100);

    expect(feedAPI.list).toHaveBeenCalledTimes(3);
    expect(invalidate).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(1_000);

    expect(feedAPI.list).toHaveBeenCalledTimes(4);
    expectItemListsInvalidatedOnce(invalidate);
  });

  it("stops polling once every pull has been observed", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list")
      .mockResolvedValueOnce(listResponse([checked(1, 100)]))
      .mockResolvedValueOnce(listResponse([checked(1, 101)]));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    await vi.advanceTimersByTimeAsync(2_100);
    expect(feedAPI.list).toHaveBeenCalledTimes(2);

    await vi.advanceTimersByTimeAsync(5_000);

    // The lists are refreshed once, and nothing keeps polling afterwards.
    expect(feedAPI.list).toHaveBeenCalledTimes(2);
    expectItemListsInvalidatedOnce(invalidate);
  });

  it("ignores an empty baseline set", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list");
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map());
    await vi.advanceTimersByTimeAsync(5_000);

    expect(feedAPI.list).not.toHaveBeenCalled();
    expect(invalidate).not.toHaveBeenCalled();
  });

  it("refreshes the lists once the 60s cap is hit with a pull never observed", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list").mockResolvedValue(listResponse([checked(1, 100)]));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    await vi.advanceTimersByTimeAsync(59_000);

    expect(invalidate).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(2_000);

    expectItemListsInvalidatedOnce(invalidate);
    // 61 polls: one per second from 0s through the capped poll at 60s.
    expect(feedAPI.list).toHaveBeenCalledTimes(61);

    await vi.advanceTimersByTimeAsync(10_000);

    expect(feedAPI.list).toHaveBeenCalledTimes(61);
  });

  it("merges a concurrent request into the running watch", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list")
      .mockResolvedValueOnce(listResponse([checked(1, 101), checked(2, 200)]))
      .mockResolvedValueOnce(listResponse([checked(1, 101), checked(2, 201)]));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    watchFeedPulls(qc, new Map([[2, 200]]));
    await vi.advanceTimersByTimeAsync(100);

    // Feed 1 is done, but feed 2 is still pending: no refresh yet.
    expect(invalidate).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(1_000);

    // A single poll loop served both requests.
    expect(feedAPI.list).toHaveBeenCalledTimes(2);
    expectItemListsInvalidatedOnce(invalidate);
  });

  it("extends the wait cap when a new request joins the watch", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list").mockResolvedValue(
      listResponse([checked(1, 100), checked(2, 200)]),
    );
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    await vi.advanceTimersByTimeAsync(50_000);
    watchFeedPulls(qc, new Map([[2, 200]]));

    // Past the first request's 60s cap, inside the extended one.
    await vi.advanceTimersByTimeAsync(20_000);
    expect(invalidate).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(41_000);
    expectItemListsInvalidatedOnce(invalidate);
  });

  it("starts a new watch after the previous one finished", async () => {
    const qc = new QueryClient();
    const list = vi
      .spyOn(feedAPI, "list")
      .mockResolvedValueOnce(listResponse([checked(1, 101)]))
      .mockResolvedValueOnce(listResponse([checked(1, 102)]));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    await vi.advanceTimersByTimeAsync(100);
    expect(invalidate).toHaveBeenCalledTimes(2);

    watchFeedPulls(qc, new Map([[1, 101]]));
    await vi.advanceTimersByTimeAsync(100);

    expect(list).toHaveBeenCalledTimes(2);
    expect(invalidate).toHaveBeenCalledTimes(4);
  });
});

describe("watchCreatedFeedPulls", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("refreshes the lists right away when the feed list cannot be fetched", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list").mockRejectedValue(new Error("offline"));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    await watchCreatedFeedPulls(qc, new Set([1]));

    expectItemListsInvalidatedOnce(invalidate);
  });

  it("does nothing when no feed was created", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list").mockResolvedValue(
      listResponse([checked(1, 100), checked(2, 0)]),
    );
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    await watchCreatedFeedPulls(qc, new Set([1, 2]));
    await vi.advanceTimersByTimeAsync(5_000);

    // A known feed that was never checked is not a created feed: no watch.
    expect(feedAPI.list).toHaveBeenCalledTimes(1);
    expect(invalidate).not.toHaveBeenCalled();
  });

  it("refreshes the lists right away when every created feed was already pulled", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list").mockResolvedValue(
      listResponse([checked(1, 100), checked(2, 150)]),
    );
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    await watchCreatedFeedPulls(qc, new Set([1]));

    expectItemListsInvalidatedOnce(invalidate);
    await vi.advanceTimersByTimeAsync(5_000);
    expect(feedAPI.list).toHaveBeenCalledTimes(1);
  });

  it("watches the created feeds that have not been pulled yet", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list")
      .mockResolvedValueOnce(listResponse([checked(1, 100), checked(2, 0)]))
      .mockResolvedValueOnce(listResponse([checked(1, 100), checked(2, 0)]))
      .mockResolvedValueOnce(listResponse([checked(1, 100), checked(2, 300)]));
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    await watchCreatedFeedPulls(qc, new Set([1]));
    expect(invalidate).not.toHaveBeenCalled();

    // The snapshot poll plus polls at 0s and 1s of the watch; feed 1 is a
    // known feed and never holds the watch open.
    await vi.advanceTimersByTimeAsync(1_100);

    expect(feedAPI.list).toHaveBeenCalledTimes(3);
    expectItemListsInvalidatedOnce(invalidate);
  });
});

describe("invalidateItemLists", () => {
  afterEach(() => {
    setViewedUnreadList(null);
  });

  // An active observer on fresh cached data: a refetch is the only reason for
  // the query function to run.
  function observe(qc: QueryClient, queryKey: readonly unknown[]) {
    const queryFn = vi.fn(async () => "fresh");
    qc.setQueryData(queryKey, "cached");
    const observer = new QueryObserver(qc, {
      queryKey,
      queryFn,
      staleTime: Infinity,
    });
    const unsubscribe = observer.subscribe(() => {});
    return { queryFn, unsubscribe };
  }

  const viewedKey = itemQueries.list({ feedId: 7, unread: true }, 10, "newest")
    .queryKey;
  const otherUnreadKey = itemQueries.list(
    { feedId: 8, unread: true },
    10,
    "newest",
  ).queryKey;
  const allKey = itemQueries.list({ feedId: 7 }, 10, "newest").queryKey;

  it("refetches every active item list when no unread list is being viewed", async () => {
    const qc = new QueryClient();
    const viewed = observe(qc, viewedKey);
    const other = observe(qc, allKey);

    invalidateItemLists(qc);

    await vi.waitFor(() => {
      expect(viewed.queryFn).toHaveBeenCalledTimes(1);
      expect(other.queryFn).toHaveBeenCalledTimes(1);
    });
    viewed.unsubscribe();
    other.unsubscribe();
  });

  it("only marks the viewed unread list stale and refetches the rest", async () => {
    const qc = new QueryClient();
    setViewedUnreadList({ feedId: 7, groupId: null });
    const viewed = observe(qc, viewedKey);
    const otherUnread = observe(qc, otherUnreadKey);
    const all = observe(qc, allKey);
    const feeds = observe(qc, queryKeys.feeds.list());

    invalidateItemLists(qc);

    await vi.waitFor(() => {
      expect(otherUnread.queryFn).toHaveBeenCalledTimes(1);
      expect(all.queryFn).toHaveBeenCalledTimes(1);
    });
    // Refetching would replace the cached pages and drop the pinned rows.
    expect(viewed.queryFn).not.toHaveBeenCalled();
    expect(qc.getQueryState(viewedKey)?.isInvalidated).toBe(true);
    // Only item queries are in scope.
    expect(feeds.queryFn).not.toHaveBeenCalled();
    for (const { unsubscribe } of [viewed, otherUnread, all, feeds]) {
      unsubscribe();
    }
  });
});
