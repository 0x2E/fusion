import { describe, expect, it, vi } from "vitest";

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

const { buildListBookmarksParams } = await import("./bookmarks");
const { normalizeBookmarkFilters } = await import("./keys");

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
