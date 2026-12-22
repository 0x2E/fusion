import { QueryClient, type InfiniteData } from "@tanstack/react-query";
import { beforeEach, describe, expect, it } from "vitest";
import type {
  Bookmark,
  Feed,
  Item,
  PaginatedListResponse,
} from "@/lib/api";
import { stubLocalStorage } from "@/test/storage";

// The items module imports the preferences store, which persists to
// localStorage; stub it before importing.
stubLocalStorage();

const {
  applyOptimisticItemReadState,
  buildListItemsParams,
  buildMarkReadScopeRequest,
  buildReadScopeParams,
  itemQueries,
  rollbackItemsMutation,
  snapshotItemsMutationState,
} = await import("./items");
const {
  normalizeBookmarkFilters,
  normalizeItemFilters,
  normalizeReadScopeFilters,
  queryKeys,
} = await import("./keys");

const filters = normalizeItemFilters({ feedId: 7 });

describe("item list request params", () => {
  it("keeps the default order without a direction parameter", () => {
    const params = buildListItemsParams(filters, null, 10, "newest");

    expect(params.direction).toBeUndefined();
  });

  it("asks for ascending order when oldest-first is selected", () => {
    const params = buildListItemsParams(filters, "100_5", 10, "oldest");

    expect(params).toMatchObject({
      feed_id: 7,
      limit: 10,
      before: "100_5",
      direction: "asc",
    });
  });

  it("sends only the active filters and no cursor on the first page", () => {
    expect(
      buildListItemsParams(
        normalizeItemFilters({ groupId: 3, unread: true }),
        null,
        20,
        "newest",
      ),
    ).toEqual({
      limit: 20,
      order_by: "pub_date",
      group_id: 3,
      unread: true,
    });
    expect(
      buildListItemsParams(normalizeItemFilters({}), null, 20, "newest"),
    ).toEqual({ limit: 20, order_by: "pub_date" });
  });

  it("caches each order separately so pages never mix directions", () => {
    expect(itemQueries.list({}, 10, "newest").queryKey).not.toEqual(
      itemQueries.list({}, 10, "oldest").queryKey,
    );
  });

  it("shares a cache entry between equivalent filters", () => {
    expect(itemQueries.list({}, 10, "newest").queryKey).toEqual(
      itemQueries.list(
        { feedId: null, groupId: null, unread: false },
        10,
        "newest",
      ).queryKey,
    );
  });
});

describe("read scope request params", () => {
  it("sends only the active scope and starred flag", () => {
    expect(
      buildReadScopeParams(
        normalizeReadScopeFilters({ feedId: 7, starred: true }),
      ),
    ).toEqual({ feed_id: 7, starred: true });
    expect(
      buildReadScopeParams(normalizeReadScopeFilters({ groupId: 3 })),
    ).toEqual({ group_id: 3 });
    expect(buildReadScopeParams(normalizeReadScopeFilters({}))).toEqual({});
  });
});

describe("mark read scope request", () => {
  const input = {
    feedId: null,
    groupId: null,
    starred: false,
    cutoff: 1_700_000_000,
    loadedIds: [1, 2],
  };

  it("always carries the cutoff and never the loaded ids", () => {
    expect(buildMarkReadScopeRequest(input)).toEqual({ cutoff: 1_700_000_000 });
  });

  it("adds the active scope and starred flag", () => {
    expect(buildMarkReadScopeRequest({ ...input, feedId: 7 })).toEqual({
      cutoff: 1_700_000_000,
      feed_id: 7,
    });
    expect(buildMarkReadScopeRequest({ ...input, groupId: 3 })).toEqual({
      cutoff: 1_700_000_000,
      group_id: 3,
    });
    expect(buildMarkReadScopeRequest({ ...input, starred: true })).toEqual({
      cutoff: 1_700_000_000,
      starred: true,
    });
  });
});

type ItemPages = InfiniteData<PaginatedListResponse<Item>, string | null>;
type BookmarkPages = InfiniteData<PaginatedListResponse<Bookmark>, string | null>;

function makeItem(id: number, overrides: Partial<Item> = {}): Item {
  return {
    id,
    feed_id: 1,
    guid: `guid-${id}`,
    title: `Item ${id}`,
    link: `https://example.com/${id}`,
    content: "",
    pub_date: id,
    unread: true,
    created_at: id,
    ...overrides,
  };
}

function makeBookmark(id: number, overrides: Partial<Bookmark> = {}): Bookmark {
  return {
    id,
    item_id: null,
    link: `https://example.com/bookmark-${id}`,
    title: `Bookmark ${id}`,
    content: "",
    pub_date: id,
    feed_name: "Feed",
    feed_id: 1,
    unread: true,
    created_at: id,
    ...overrides,
  };
}

function makeFeed(id: number, unreadCount: number): Feed {
  return {
    id,
    group_id: 1,
    name: `Feed ${id}`,
    link: `https://example.com/feed-${id}.xml`,
    suspended: false,
    fetch_full_content: false,
    created_at: 0,
    updated_at: 0,
    fetch_state: {
      expires_at: 0,
      last_checked_at: 0,
      next_check_at: 0,
      last_http_status: 0,
      retry_after_until: 0,
      last_success_at: 0,
      last_error_at: 0,
      consecutive_failures: 0,
    },
    unread_count: unreadCount,
    item_count: 100,
  };
}

function pages<T>(data: T[]): InfiniteData<PaginatedListResponse<T>, string | null> {
  return {
    pages: [{ data, total: data.length, next_cursor: null }],
    pageParams: [null],
  };
}

const unreadListKey = itemQueries.list({ unread: true }, 10, "newest").queryKey;
const allListKey = itemQueries.list({}, 10, "newest").queryKey;
const bookmarkListKey = queryKeys.bookmarks.list(
  normalizeBookmarkFilters({}),
  10,
  "newest",
);

function listItems(qc: QueryClient, key: typeof unreadListKey): Item[] {
  return qc.getQueryData<ItemPages>(key)?.pages.flatMap((p) => p.data) ?? [];
}

function unreadOf(qc: QueryClient, key: typeof unreadListKey): boolean[] {
  return listItems(qc, key).map((item) => item.unread);
}

function feedUnreadCounts(qc: QueryClient): number[] {
  return (qc.getQueryData<Feed[]>(queryKeys.feeds.list()) ?? []).map(
    (feed) => feed.unread_count,
  );
}

function bookmarkUnread(qc: QueryClient): boolean[] {
  return (
    qc
      .getQueryData<BookmarkPages>(bookmarkListKey)
      ?.pages.flatMap((p) => p.data.map((bookmark) => bookmark.unread)) ?? []
  );
}

let qc: QueryClient;

beforeEach(() => {
  qc = new QueryClient();
});

function apply(ids: number[], targetUnread: boolean) {
  applyOptimisticItemReadState(
    qc,
    ids,
    targetUnread,
    qc.getQueryData<Feed[]>(queryKeys.feeds.list()),
  );
}

describe("snapshotItemsMutationState", () => {
  it("captures every cache the optimistic update may touch", () => {
    const list = pages([makeItem(1)]);
    const detail = makeItem(1);
    const feeds = [makeFeed(1, 1)];
    const bookmarks = pages([makeBookmark(1)]);
    qc.setQueryData(unreadListKey, list);
    qc.setQueryData(queryKeys.items.detail(1), detail);
    qc.setQueryData(queryKeys.feeds.list(), feeds);
    qc.setQueryData(bookmarkListKey, bookmarks);

    const context = snapshotItemsMutationState(qc, [1, 2]);

    expect(context.prevItemLists).toEqual([[unreadListKey, list]]);
    // An id without a cached detail is recorded as undefined, not skipped.
    expect(context.prevItemDetails).toEqual([
      [1, detail],
      [2, undefined],
    ]);
    expect(context.prevFeeds).toBe(feeds);
    expect(context.prevBookmarkLists).toEqual([[bookmarkListKey, bookmarks]]);
  });

  it("records empty caches as empty", () => {
    const context = snapshotItemsMutationState(qc, [1]);

    expect(context.prevItemLists).toEqual([]);
    expect(context.prevItemDetails).toEqual([[1, undefined]]);
    expect(context.prevFeeds).toBeUndefined();
    expect(context.prevBookmarkLists).toEqual([]);
  });
});

describe("applyOptimisticItemReadState", () => {
  it("marks the item read in every cached list that contains it", () => {
    qc.setQueryData(unreadListKey, pages([makeItem(1), makeItem(2)]));
    qc.setQueryData(allListKey, pages([makeItem(1), makeItem(3)]));

    apply([1], false);

    expect(unreadOf(qc, unreadListKey)).toEqual([false, true]);
    expect(unreadOf(qc, allListKey)).toEqual([false, true]);
  });

  it("counts an item cached in several lists once in the feed's unread count", () => {
    qc.setQueryData(unreadListKey, pages([makeItem(1)]));
    qc.setQueryData(allListKey, pages([makeItem(1)]));
    qc.setQueryData(
      itemQueries.list({ feedId: 1 }, 10, "newest").queryKey,
      pages([makeItem(1)]),
    );
    qc.setQueryData(queryKeys.feeds.list(), [makeFeed(1, 5)]);

    apply([1], false);

    expect(feedUnreadCounts(qc)).toEqual([4]);
  });

  it("applies the delta of each feed separately", () => {
    qc.setQueryData(
      allListKey,
      pages([
        makeItem(1, { feed_id: 1 }),
        makeItem(2, { feed_id: 1 }),
        makeItem(3, { feed_id: 2 }),
        makeItem(4, { feed_id: 3 }),
      ]),
    );
    qc.setQueryData(queryKeys.feeds.list(), [
      makeFeed(1, 5),
      makeFeed(2, 5),
      makeFeed(3, 5),
    ]);

    apply([1, 2, 3], false);

    expect(feedUnreadCounts(qc)).toEqual([3, 4, 5]);
  });

  it("raises the unread count when marking unread", () => {
    qc.setQueryData(allListKey, pages([makeItem(1, { unread: false })]));
    qc.setQueryData(queryKeys.feeds.list(), [makeFeed(1, 2)]);

    apply([1], true);

    expect(unreadOf(qc, allListKey)).toEqual([true]);
    expect(feedUnreadCounts(qc)).toEqual([3]);
  });

  it("leaves items that already have the target state alone", () => {
    qc.setQueryData(allListKey, pages([makeItem(1, { unread: false })]));
    qc.setQueryData(queryKeys.feeds.list(), [makeFeed(1, 2)]);

    apply([1], false);

    expect(feedUnreadCounts(qc)).toEqual([2]);
  });

  it("never lets an unread count go below zero", () => {
    qc.setQueryData(allListKey, pages([makeItem(1), makeItem(2)]));
    qc.setQueryData(queryKeys.feeds.list(), [makeFeed(1, 1)]);

    apply([1, 2], false);

    expect(feedUnreadCounts(qc)).toEqual([0]);
  });

  it("does not touch the feed cache when none was loaded", () => {
    qc.setQueryData(allListKey, pages([makeItem(1)]));

    apply([1], false);

    expect(qc.getQueryData(queryKeys.feeds.list())).toBeUndefined();
  });

  it("updates the cached item detail", () => {
    qc.setQueryData(queryKeys.items.detail(1), makeItem(1));

    apply([1], false);

    expect(qc.getQueryData<Item>(queryKeys.items.detail(1))?.unread).toBe(false);
  });

  it("mirrors the change into bookmarks by item id", () => {
    qc.setQueryData(allListKey, pages([makeItem(1)]));
    qc.setQueryData(
      bookmarkListKey,
      pages([
        makeBookmark(10, { item_id: 1, link: "https://example.com/elsewhere" }),
        makeBookmark(11, { item_id: 2 }),
      ]),
    );

    apply([1], false);

    expect(bookmarkUnread(qc)).toEqual([false, true]);
  });

  it("mirrors the change into an orphan bookmark that shares the item's link", () => {
    qc.setQueryData(allListKey, pages([makeItem(1)]));
    qc.setQueryData(
      bookmarkListKey,
      pages([
        makeBookmark(10, { item_id: null, link: "https://example.com/1" }),
        makeBookmark(11, { item_id: null, link: "https://example.com/other" }),
      ]),
    );

    apply([1], false);

    expect(bookmarkUnread(qc)).toEqual([false, true]);
  });

  it("matches bookmarks by the link of a cached detail when the item is in no list", () => {
    qc.setQueryData(queryKeys.items.detail(1), makeItem(1));
    qc.setQueryData(
      bookmarkListKey,
      pages([makeBookmark(10, { item_id: null, link: "https://example.com/1" })]),
    );

    apply([1], false);

    expect(bookmarkUnread(qc)).toEqual([false]);
  });

  it("never matches bookmarks by an empty link", () => {
    qc.setQueryData(allListKey, pages([makeItem(1, { link: "" })]));
    qc.setQueryData(
      bookmarkListKey,
      pages([makeBookmark(10, { item_id: null, link: "" })]),
    );

    apply([1], false);

    expect(unreadOf(qc, allListKey)).toEqual([false]);
    expect(bookmarkUnread(qc)).toEqual([true]);
  });

  it("keeps the bookmark cache object when nothing in it changes", () => {
    const bookmarks = pages([makeBookmark(10, { item_id: 2 })]);
    qc.setQueryData(allListKey, pages([makeItem(1)]));
    qc.setQueryData(bookmarkListKey, bookmarks);

    apply([1], false);

    expect(qc.getQueryData(bookmarkListKey)).toBe(bookmarks);
  });
});

describe("rollbackItemsMutation", () => {
  it("restores the lists, details, feeds and bookmarks to the snapshot", () => {
    const list = pages([makeItem(1), makeItem(2)]);
    const detail = makeItem(1);
    const feeds = [makeFeed(1, 5)];
    const bookmarks = pages([makeBookmark(10, { item_id: 1 })]);
    qc.setQueryData(allListKey, list);
    qc.setQueryData(queryKeys.items.detail(1), detail);
    qc.setQueryData(queryKeys.feeds.list(), feeds);
    qc.setQueryData(bookmarkListKey, bookmarks);
    const context = snapshotItemsMutationState(qc, [1]);
    apply([1], false);
    expect(feedUnreadCounts(qc)).toEqual([4]);

    rollbackItemsMutation(qc, context);

    expect(qc.getQueryData(allListKey)).toEqual(list);
    expect(qc.getQueryData(queryKeys.items.detail(1))).toEqual(detail);
    expect(qc.getQueryData(queryKeys.feeds.list())).toEqual(feeds);
    expect(qc.getQueryData(bookmarkListKey)).toEqual(bookmarks);
  });

  it("restores a feed cache that held no change but was recorded", () => {
    const feeds = [makeFeed(1, 5)];
    qc.setQueryData(queryKeys.feeds.list(), feeds);
    const context = snapshotItemsMutationState(qc, []);
    qc.setQueryData(queryKeys.feeds.list(), [makeFeed(1, 0)]);

    rollbackItemsMutation(qc, context);

    expect(qc.getQueryData(queryKeys.feeds.list())).toEqual(feeds);
  });

  it("removes a detail entry that was synthesized optimistically", () => {
    qc.setQueryData(allListKey, pages([makeItem(1)]));
    const context = snapshotItemsMutationState(qc, [1]);
    apply([1], false);
    expect(qc.getQueryData(queryKeys.items.detail(1))).toBeDefined();

    rollbackItemsMutation(qc, context);

    expect(qc.getQueryData(queryKeys.items.detail(1))).toBeUndefined();
  });

  it("does nothing without a snapshot", () => {
    qc.setQueryData(allListKey, pages([makeItem(1)]));

    rollbackItemsMutation(qc, undefined);

    expect(unreadOf(qc, allListKey)).toEqual([true]);
  });
});
