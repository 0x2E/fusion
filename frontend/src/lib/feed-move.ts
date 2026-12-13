// Moving feeds between groups is one request per feed, so a single failure
// (a deleted feed, a flaky network) must not abort the rest: the caller reports
// exactly the feeds left behind instead of an all-or-nothing error.

export interface MoveFeedsResult<T> {
  moved: T[];
  failed: T[];
}

export async function moveFeeds<T>(
  feeds: readonly T[],
  move: (feed: T) => Promise<unknown>,
): Promise<MoveFeedsResult<T>> {
  const results = await Promise.allSettled(feeds.map((feed) => move(feed)));
  const moved: T[] = [];
  const failed: T[] = [];

  results.forEach((result, index) => {
    if (result.status === "fulfilled") {
      moved.push(feeds[index]);
    } else {
      failed.push(feeds[index]);
    }
  });

  return { moved, failed };
}
