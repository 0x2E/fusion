import { describe, expect, it } from "vitest";
import { stubLocalStorage } from "@/test/storage";
import { isViewedUnreadListQuery } from "./viewed-unread-list";

// itemQueries imports the preferences store, which persists to localStorage.
stubLocalStorage();
const { itemQueries } = await import("@/queries/items");

const viewed = { feedId: 7, groupId: null };

// Built with the real query options so the test follows the key layout that
// production code registers lists under.
function itemListKey(
  feedId: number | null,
  groupId: number | null,
  unread: boolean,
) {
  return itemQueries.list({ feedId, groupId, unread }, 20, "newest").queryKey;
}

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
