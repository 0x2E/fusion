import { describe, expect, it } from "vitest";
import { sortByName } from "./name-order";

function names(items: Array<{ name: string }>): string[] {
  return items.map((item) => item.name);
}

describe("sortByName", () => {
  it("orders names case-insensitively", () => {
    const items = [{ name: "beta" }, { name: "Alpha" }, { name: "gamma" }];

    expect(names(sortByName(items, "en"))).toEqual([
      "Alpha",
      "beta",
      "gamma",
    ]);
  });

  it("compares embedded numbers numerically", () => {
    const items = [{ name: "10 Misc" }, { name: "2 News" }, { name: "1 Work" }];

    expect(names(sortByName(items, "en"))).toEqual([
      "1 Work",
      "2 News",
      "10 Misc",
    ]);
  });

  it("uses the locale's collation for non-Latin names", () => {
    const items = [{ name: "上海" }, { name: "北京" }, { name: "广州" }];

    expect(names(sortByName(items, "zh"))).toEqual(["北京", "广州", "上海"]);
  });

  it("sorts by name, not by the default group's id", () => {
    const groups = [
      { id: 1, name: "Zeta" },
      { id: 2, name: "Alpha" },
    ];

    expect(names(sortByName(groups, "en"))).toEqual(["Alpha", "Zeta"]);
  });

  it("returns a sorted copy without touching the input", () => {
    const items = [{ name: "b" }, { name: "a" }];

    const sorted = sortByName(items, "en");

    expect(sorted).not.toBe(items);
    expect(names(sorted)).toEqual(["a", "b"]);
    expect(names(items)).toEqual(["b", "a"]);
  });
});
