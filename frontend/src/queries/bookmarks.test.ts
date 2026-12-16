import { describe, expect, it, vi } from "vitest";
import type { Bookmark } from "@/lib/api";
import type { BookmarksInfiniteData } from "./bookmarks";
import type { ArticleOrder } from "@/store/preferences";

// The bookmarks module imports the preferences store, which persists to
// localStorage; stub it before importing.
vi.stubGlobal("localStorage", {
  getItem: () => null,
  setItem: () => undefined,
  removeItem: () => undefined,
  clear: () => undefined,
  key: () => null,
  length: 0,
});

const {
  applyCreatedBookmark,
  buildListBookmarksParams,
  createBookmarkMatcher,
} = await import("./bookmarks");
const { normalizeBookmarkFilters, queryKeys } = await import("./keys");
const { QueryClient } = await import("@tanstack/react-query");

const filters = normalizeBookmarkFilters({ groupId: 3 });

describe("bookmark list request params", () => {
  it("keeps the default order without a direction parameter", () => {
    const params = buildListBookmarksParams(filters, null, 10, "newest");

    expect(params.direction).toBeUndefined();
  });

  it("asks for ascending order when oldest-first is selected", () => {
    const params = buildListBookmarksParams(filters, "200_4", 10, "oldest");

    expect(params).toMatchObject({
      group_id: 3,
      limit: 10,
      before: "200_4",
      direction: "asc",
    });
  });
});

function makeBookmark(id: number): Bookmark {
  return {
    id,
    item_id: id,
    link: `https://example.com/${id}`,
    title: `Bookmark ${id}`,
    content: "",
    pub_date: id,
    feed_name: "Feed",
    feed_id: 1,
    unread: false,
    created_at: id,
  };
}

function makeList(data: Bookmark[], total = data.length): BookmarksInfiniteData {
  return {
    pages: [{ data, total, next_cursor: null }],
    pageParams: [null],
  };
}

function listKey(order: ArticleOrder) {
  return queryKeys.bookmarks.list(normalizeBookmarkFilters({}), 10, order);
}

describe("applyCreatedBookmark", () => {
  it("prepends a new bookmark only to a newest-first list", () => {
    const qc = new QueryClient();
    const newestKey = listKey("newest");
    const oldestKey = listKey("oldest");
    const oldest = makeList([makeBookmark(1)]);
    qc.setQueryData(newestKey, makeList([makeBookmark(1)]));
    qc.setQueryData(oldestKey, oldest);

    applyCreatedBookmark(qc, makeBookmark(9));

    expect(qc.getQueryData<BookmarksInfiniteData>(newestKey)?.pages[0]).toEqual(
      {
        data: [makeBookmark(9), makeBookmark(1)],
        total: 2,
        next_cursor: null,
      },
    );
    expect(qc.getQueryData(oldestKey)).toBe(oldest);
  });

  it("updates an already-listed bookmark in place without bumping the total", () => {
    const qc = new QueryClient();
    const key = listKey("newest");
    qc.setQueryData(key, makeList([makeBookmark(1), makeBookmark(2)]));

    applyCreatedBookmark(qc, { ...makeBookmark(2), title: "Renamed" });

    const page = qc.getQueryData<BookmarksInfiniteData>(key)?.pages[0];
    expect(page?.total).toBe(2);
    expect(page?.data.map((b) => b.title)).toEqual(["Bookmark 1", "Renamed"]);
  });
});


describe("bookmark item identity matching", () => {
  it("matches by item id or equal non-empty link", () => {
    const shared = {
      ...makeBookmark(1),
      item_id: 10,
      link: "https://example.com/shared",
    };
    const match = createBookmarkMatcher([shared]);

    expect(match(10, "https://example.com/other")).toBe(shared);
    expect(match(20, "https://example.com/shared")).toBe(shared);
    expect(match(20, "https://example.com/other")).toBeUndefined();
  });

  it("never matches two empty links by link", () => {
    const emptyA = { ...makeBookmark(1), item_id: 10, link: "" };
    const emptyB = { ...makeBookmark(2), item_id: 20, link: "" };
    const match = createBookmarkMatcher([emptyA, emptyB]);

    expect(match(10, "")).toBe(emptyA);
    expect(match(20, "")).toBe(emptyB);
    expect(match(30, "")).toBeUndefined();
    expect(match(-1, "")).toBeUndefined();
  });

  it("updates an existing shared-link bookmark in place", () => {
    const qc = new QueryClient();
    const key = listKey("newest");
    qc.setQueryData(
      key,
      makeList([
        {
          ...makeBookmark(1),
          item_id: 10,
          link: "https://example.com/shared",
        },
      ]),
    );

    applyCreatedBookmark(qc, {
      ...makeBookmark(2),
      item_id: 20,
      link: "https://example.com/shared",
      title: "Shared link update",
    });

    const page = qc.getQueryData<BookmarksInfiniteData>(key)?.pages[0];
    expect(page?.total).toBe(1);
    expect(page?.data).toHaveLength(1);
    expect(page?.data[0].title).toBe("Shared link update");
  });

  it("does not treat two empty-link bookmarks as the same bookmark", () => {
    const qc = new QueryClient();
    const key = listKey("newest");
    qc.setQueryData(
      key,
      makeList([{ ...makeBookmark(1), item_id: 10, link: "" }]),
    );

    applyCreatedBookmark(qc, {
      ...makeBookmark(2),
      item_id: 20,
      link: "",
    });

    const page = qc.getQueryData<BookmarksInfiniteData>(key)?.pages[0];
    expect(page?.total).toBe(2);
    expect(page?.data.map((b) => b.id)).toEqual([2, 1]);
  });

  it("matches an orphan bookmark by its synthetic negative id", () => {
    const orphan = { ...makeBookmark(7), item_id: null, link: "" };
    const match = createBookmarkMatcher([orphan]);

    expect(match(-7, "")).toBe(orphan);
  });
});
