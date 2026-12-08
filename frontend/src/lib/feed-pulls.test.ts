import { QueryClient } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { feedAPI, type Feed, type ListResponse } from "@/lib/api";
import {
  dropObservedPullFeeds,
  feedsAwaitingPull,
  mergePullBaselines,
  refreshAllBaselines,
  watchFeedPulls,
} from "./feed-pulls";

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

describe("watchFeedPulls", () => {
  const listResponse = (feeds: Feed[]): ListResponse<Feed> => ({
    data: feeds,
    total: feeds.length,
  });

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
      .mockResolvedValueOnce(
        listResponse([
          feed(1, { fetch_state: fetchState({ last_checked_at: 100 }) }),
        ]),
      )
      .mockRejectedValueOnce(new Error("fetch cancelled"))
      .mockResolvedValueOnce(
        listResponse([
          feed(1, { fetch_state: fetchState({ last_checked_at: 101 }) }),
        ]),
      );
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    await vi.advanceTimersByTimeAsync(3_100);

    // A failed poll carries no completion signal: the watch must keep polling
    // until the pull is actually observed, not refresh the lists early.
    expect(feedAPI.list).toHaveBeenCalledTimes(4);
    expect(invalidate).toHaveBeenCalled();
  });

  it("stops polling once every pull has been observed", async () => {
    const qc = new QueryClient();
    vi.spyOn(feedAPI, "list")
      .mockResolvedValueOnce(
        listResponse([
          feed(1, { fetch_state: fetchState({ last_checked_at: 100 }) }),
        ]),
      )
      .mockResolvedValueOnce(
        listResponse([
          feed(1, { fetch_state: fetchState({ last_checked_at: 101 }) }),
        ]),
      );
    const invalidate = vi.spyOn(qc, "invalidateQueries");

    watchFeedPulls(qc, new Map([[1, 100]]));
    await vi.advanceTimersByTimeAsync(2_100);
    expect(feedAPI.list).toHaveBeenCalledTimes(2);

    await vi.advanceTimersByTimeAsync(5_000);

    // The lists are refreshed once, and nothing keeps polling afterwards.
    expect(feedAPI.list).toHaveBeenCalledTimes(2);
    expect(invalidate).toHaveBeenCalledTimes(2);
  });
});
