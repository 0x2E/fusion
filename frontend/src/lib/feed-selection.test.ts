import { describe, expect, it } from "vitest";
import {
  getGroupSelectionStatus,
  pruneSelection,
  setFeedsSelected,
  toggleFeedSelection,
} from "./feed-selection";

describe("toggleFeedSelection", () => {
  it("adds a feed that is not selected yet", () => {
    const selection = toggleFeedSelection(new Set([1]), 2);

    expect([...selection]).toEqual([1, 2]);
  });

  it("removes a feed that is already selected", () => {
    const selection = toggleFeedSelection(new Set([1, 2]), 2);

    expect([...selection]).toEqual([1]);
  });

  it("leaves the source selection untouched", () => {
    const current = new Set([1]);

    const selection = toggleFeedSelection(current, 2);

    expect(selection).not.toBe(current);
    expect([...current]).toEqual([1]);
  });
});

describe("setFeedsSelected", () => {
  it("selects every feed of a group", () => {
    const selection = setFeedsSelected(new Set([9]), [2, 3], true);

    expect([...selection].sort()).toEqual([2, 3, 9]);
  });

  it("deselects only the feeds of that group", () => {
    const selection = setFeedsSelected(new Set([2, 3, 4]), [2, 3], false);

    expect([...selection]).toEqual([4]);
  });
});

describe("getGroupSelectionStatus", () => {
  it("is none when no feed of the group is selected", () => {
    expect(getGroupSelectionStatus(new Set([9]), [2, 3])).toBe("none");
  });

  it("is partial when only some feeds of the group are selected", () => {
    expect(getGroupSelectionStatus(new Set([2]), [2, 3])).toBe("partial");
  });

  it("is all when every feed of the group is selected", () => {
    expect(getGroupSelectionStatus(new Set([2, 3]), [2, 3])).toBe("all");
  });

  it("is none for an empty group, so the header does not look selected", () => {
    expect(getGroupSelectionStatus(new Set(), [])).toBe("none");
  });
});

describe("pruneSelection", () => {
  it("drops selected feeds that a filter made invisible", () => {
    const selection = pruneSelection(new Set([1, 2]), new Set([2, 3]));

    expect([...selection]).toEqual([2]);
  });

  it("keeps the same set when every selected feed is still visible", () => {
    const current = new Set([2]);

    const selection = pruneSelection(current, new Set([2, 3]));

    expect(selection).toBe(current);
  });
});

