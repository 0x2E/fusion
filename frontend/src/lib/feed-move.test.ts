import { describe, expect, it } from "vitest";
import { moveFeeds } from "./feed-move";

const feeds = [{ id: 1 }, { id: 2 }, { id: 3 }];

describe("moveFeeds", () => {
  it("moves every feed and reports them as moved", async () => {
    const requested: number[] = [];

    const result = await moveFeeds(feeds, async (feed) => {
      requested.push(feed.id);
    });

    expect(requested).toEqual([1, 2, 3]);
    expect(result).toEqual({ moved: feeds, failed: [] });
  });

  it("reports the feeds that failed while the others still move", async () => {
    const result = await moveFeeds(feeds, async (feed) => {
      if (feed.id === 2) {
        throw new Error("network down");
      }
    });

    expect(result.moved).toEqual([{ id: 1 }, { id: 3 }]);
    expect(result.failed).toEqual([{ id: 2 }]);
  });
});
