import { describe, expect, it } from "vitest";
import type { Feed } from "@/lib/api";
import {
  isSidebarGroupVisible,
  visibleSidebarFeeds,
  type SidebarFeedFilter,
} from "./sidebar-feed-filter";

function makeFeed(id: number, overrides: Partial<Feed> = {}): Feed {
  return {
    id,
    group_id: 0,
    name: `Feed ${id}`,
    link: `https://example.com/${id}`,
    suspended: false,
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
    unread_count: 0,
    item_count: 0,
    ...overrides,
  };
}

function makeFilter(
  overrides: Partial<SidebarFeedFilter> = {},
): SidebarFeedFilter {
  return {
    onlyUnread: true,
    selectedFeedId: null,
    selectedGroupId: null,
    ...overrides,
  };
}

function ids(feeds: Feed[]): number[] {
  return feeds.map((feed) => feed.id);
}

describe("visibleSidebarFeeds", () => {
  it("shows every feed while the preference is off", () => {
    const feeds = [
      makeFeed(1, { group_id: 3, unread_count: 5 }),
      makeFeed(2, { group_id: 3 }),
    ];

    expect(
      ids(visibleSidebarFeeds(feeds, makeFilter({ onlyUnread: false }))),
    ).toEqual([1, 2]);
  });

  it("hides a grouped feed with no unread articles", () => {
    const feeds = [
      makeFeed(1, { group_id: 3, unread_count: 5 }),
      makeFeed(2, { group_id: 3 }),
    ];

    expect(ids(visibleSidebarFeeds(feeds, makeFilter()))).toEqual([1]);
  });

  it("hides an ungrouped feed with no unread articles", () => {
    expect(
      ids(visibleSidebarFeeds([makeFeed(1, { group_id: 0 })], makeFilter())),
    ).toEqual([]);
  });

  it("keeps the feed being viewed visible after its last article is read", () => {
    const feeds = [makeFeed(1), makeFeed(2)];

    expect(
      ids(visibleSidebarFeeds(feeds, makeFilter({ selectedFeedId: 2 }))),
    ).toEqual([2]);
  });

  it("filters the feeds of the group being viewed like any other", () => {
    const feeds = [
      makeFeed(1, { group_id: 3 }),
      makeFeed(2, { group_id: 3 }),
      makeFeed(3, { group_id: 4, unread_count: 2 }),
    ];

    expect(
      ids(visibleSidebarFeeds(feeds, makeFilter({ selectedGroupId: 3 }))),
    ).toEqual([3]);
  });

  it("shows no feeds for an open group whose feeds are all read", () => {
    const feeds = [makeFeed(1, { group_id: 3 }), makeFeed(2, { group_id: 3 })];

    expect(
      ids(visibleSidebarFeeds(feeds, makeFilter({ selectedGroupId: 3 }))),
    ).toEqual([]);
  });

  it("keeps the selected feed visible inside the open group", () => {
    const feeds = [
      makeFeed(1, { group_id: 3 }),
      makeFeed(2, { group_id: 3 }),
    ];

    expect(
      ids(
        visibleSidebarFeeds(
          feeds,
          makeFilter({ selectedGroupId: 3, selectedFeedId: 2 }),
        ),
      ),
    ).toEqual([2]);
  });
});

describe("isSidebarGroupVisible", () => {
  it("shows a group whose feeds are all read while the preference is off", () => {
    const feeds = [makeFeed(1, { group_id: 3 }), makeFeed(2, { group_id: 3 })];

    expect(
      isSidebarGroupVisible(3, feeds, makeFilter({ onlyUnread: false })),
    ).toBe(true);
  });

  it("hides a group whose feeds are all read", () => {
    const feeds = [makeFeed(1, { group_id: 3 }), makeFeed(2, { group_id: 3 })];

    expect(isSidebarGroupVisible(3, feeds, makeFilter())).toBe(false);
  });

  it("hides an empty group", () => {
    expect(isSidebarGroupVisible(3, [], makeFilter())).toBe(false);
  });

  it("shows a group while any of its feeds has unread articles", () => {
    const feeds = [
      makeFeed(1, { group_id: 3 }),
      makeFeed(2, { group_id: 3, unread_count: 1 }),
    ];

    expect(isSidebarGroupVisible(3, feeds, makeFilter())).toBe(true);
  });

  it("keeps the group being viewed visible after all its articles are read", () => {
    const feeds = [makeFeed(1, { group_id: 3 })];

    expect(
      isSidebarGroupVisible(3, feeds, makeFilter({ selectedGroupId: 3 })),
    ).toBe(true);
  });

  it("keeps a group visible while the feed being viewed is inside it", () => {
    const feeds = [makeFeed(1, { group_id: 3 }), makeFeed(2, { group_id: 3 })];

    expect(
      isSidebarGroupVisible(3, feeds, makeFilter({ selectedFeedId: 2 })),
    ).toBe(true);
  });

  it("still hides another fully read group while a group is selected", () => {
    const groupFeeds = [makeFeed(2, { group_id: 4 })];

    expect(
      isSidebarGroupVisible(4, groupFeeds, makeFilter({ selectedGroupId: 3 })),
    ).toBe(false);
  });
});
