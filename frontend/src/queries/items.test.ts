import { describe, expect, it, vi } from "vitest";

// The items module imports the preferences store, which persists to
// localStorage; stub it before importing.
vi.stubGlobal("localStorage", {
  getItem: () => null,
  setItem: () => undefined,
  removeItem: () => undefined,
  clear: () => undefined,
  key: () => null,
  length: 0,
});

const { buildListItemsParams, buildReadScopeParams, itemQueries } =
  await import("./items");
const { normalizeItemFilters, normalizeReadScopeFilters } = await import(
  "./keys"
);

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

  it("caches each order separately so pages never mix directions", () => {
    expect(itemQueries.list({}, 10, "newest").queryKey).not.toEqual(
      itemQueries.list({}, 10, "oldest").queryKey,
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
