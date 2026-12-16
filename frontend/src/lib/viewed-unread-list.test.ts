import { afterEach, describe, expect, it } from "vitest";
import { normalizeItemFilters, queryKeys } from "@/queries/keys";
import {
  getViewedUnreadList,
  isViewedUnreadListQuery,
  setViewedUnreadList,
} from "./viewed-unread-list";

const viewed = { feedId: 7, groupId: null };

function itemListKey(
  feedId: number | null,
  groupId: number | null,
  unread: boolean,
) {
  // Mirrors itemQueries.list: the normalized filters plus the page size.
  return [
    ...queryKeys.items.lists(),
    normalizeItemFilters({ feedId, groupId, unread }),
    20,
  ] as const;
}

afterEach(() => setViewedUnreadList(null));

describe("viewed unread list registration", () => {
  it("tracks and clears the list reported by the reading view", () => {
    setViewedUnreadList(viewed);
    expect(getViewedUnreadList()).toEqual(viewed);

    setViewedUnreadList(null);
    expect(getViewedUnreadList()).toBeNull();
  });
});

describe("isViewedUnreadListQuery", () => {
  it("matches the unread list being viewed", () => {
    expect(isViewedUnreadListQuery(itemListKey(7, null, true), viewed)).toBe(
      true,
    );
  });

  it("does not match other filters, lists, or item details", () => {
    expect(isViewedUnreadListQuery(itemListKey(7, null, false), viewed)).toBe(
      false,
    );
    expect(isViewedUnreadListQuery(itemListKey(8, null, true), viewed)).toBe(
      false,
    );
    expect(isViewedUnreadListQuery(itemListKey(null, 2, true), viewed)).toBe(
      false,
    );
    expect(isViewedUnreadListQuery(["items", "detail", 7], viewed)).toBe(false);
    expect(isViewedUnreadListQuery(itemListKey(7, null, true), null)).toBe(
      false,
    );
  });

  it("matches group-scoped unread lists", () => {
    const groupViewed = { feedId: null, groupId: 2 };
    expect(
      isViewedUnreadListQuery(itemListKey(null, 2, true), groupViewed),
    ).toBe(true);
    expect(
      isViewedUnreadListQuery(itemListKey(null, 3, true), groupViewed),
    ).toBe(false);
  });
});
