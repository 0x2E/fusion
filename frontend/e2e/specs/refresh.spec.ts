import {
  expect,
  test,
  pullTimeoutMs,
  type Api,
  type Page,
} from "../fixtures/app";
import {
  readRefreshedRssFeed,
  refreshedRssFeed,
  rssFeed,
} from "../fixtures/feeds";

async function startRefreshAll(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Manage Feeds" }).click();
  await page.getByRole("button", { name: "Refresh All" }).click();

  const confirm = page.getByRole("dialog", { name: "Refresh All Feeds" });
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Refresh" }).click();
  await expect(confirm).toBeHidden();
}

async function lastCheckedAt(api: Api, feedId: number): Promise<number> {
  const feeds = await api.listFeeds();
  return (
    feeds.find((feed) => feed.id === feedId)?.fetch_state.last_checked_at ?? 0
  );
}

// last_checked_at has one-second resolution, so a pull that finishes in the
// same second as its baseline is indistinguishable from no pull. Let the clock
// cross the baseline second before releasing a held pull so the watcher can
// observe it.
async function waitPastBaseline(api: Api, feedId: number): Promise<void> {
  const baseline = await lastCheckedAt(api, feedId);
  await expect
    .poll(() => Math.floor(Date.now() / 1000), { timeout: pullTimeoutMs })
    .toBeGreaterThan(baseline);
}

test("lists articles published after a refresh once the background pull finishes", async ({
  page,
  api,
  feedServer,
  seedFeed,
}) => {
  const { feed } = await seedFeed({
    fixture: rssFeed,
    name: "Refresh Feed",
    groupName: "Refresh",
  });

  await page.goto("/all");
  const main = page.getByRole("main");
  await expect(main.getByText("RSS item one")).toBeVisible();

  feedServer.setContent(rssFeed.path, await readRefreshedRssFeed());
  const held = feedServer.hold(rssFeed.path);
  await startRefreshAll(page);
  await held.waitForRequest();
  await waitPastBaseline(api, feed.id);

  // Return to the list while the pull is still blocked on the origin: it must
  // update on its own when the pull lands, instead of waiting out the
  // staleTime window.
  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(main.getByText("RSS item one")).toBeVisible();
  await expect(main.getByText(refreshedRssFeed.newItemTitle)).toBeHidden();

  held.release();
  await expect(main.getByText(refreshedRssFeed.newItemTitle)).toBeVisible({
    timeout: pullTimeoutMs,
  });
});

test("waits for its own pull when another pull updated the server after the list was cached", async ({
  page,
  api,
  feedServer,
  seedFeed,
}) => {
  const { feed } = await seedFeed({
    fixture: rssFeed,
    name: "Refresh Feed",
    groupName: "Refresh",
  });

  await page.goto("/all");
  const main = page.getByRole("main");
  await expect(main.getByText("RSS item one")).toBeVisible();

  // Simulate a periodic pull landing after this page cached the feed list. Its
  // cached check time is now stale, so using it as the baseline would mistake
  // this pull for the manual one and refresh the lists before the manual pull
  // lands. Timestamps are second-granular, so wait until the initial pull is
  // at least a second old to keep the two values distinct.
  await expect
    .poll(
      async () =>
        Math.floor(Date.now() / 1000) - (await lastCheckedAt(api, feed.id)),
      { timeout: pullTimeoutMs },
    )
    .toBeGreaterThan(0);
  const scheduledCheck = await lastCheckedAt(api, feed.id);
  await api.refreshFeed(feed.id);
  await expect
    .poll(() => lastCheckedAt(api, feed.id), { timeout: pullTimeoutMs })
    .not.toBe(scheduledCheck);

  feedServer.setContent(rssFeed.path, await readRefreshedRssFeed());
  const held = feedServer.hold(rssFeed.path);
  await startRefreshAll(page);
  await held.waitForRequest();
  await waitPastBaseline(api, feed.id);

  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(main.getByText("RSS item one")).toBeVisible();
  await expect(main.getByText(refreshedRssFeed.newItemTitle)).toBeHidden();

  held.release();
  await expect(main.getByText(refreshedRssFeed.newItemTitle)).toBeVisible({
    timeout: pullTimeoutMs,
  });
});

test("keeps a just-read article in the unread view when a background pull finishes", async ({
  page,
  api,
  feedServer,
  seedFeed,
}) => {
  // New installs mark an article read on open; this spec drives read state by hand.
  await api.setAutoMarkRead("off");
  const { feed } = await seedFeed({
    fixture: rssFeed,
    name: "Refresh Feed",
    groupName: "Refresh",
  });

  await page.goto("/unread");
  await expect(
    page.getByRole("button", { name: `Unread ${rssFeed.itemCount}` }),
  ).toBeVisible();

  feedServer.setContent(rssFeed.path, await readRefreshedRssFeed());
  const held = feedServer.hold(rssFeed.path);
  await startRefreshAll(page);
  await held.waitForRequest();
  await waitPastBaseline(api, feed.id);

  // Come back to the unread list while the pull is still running, then mark an
  // article read: the row stays grayed as the in-place undo affordance. The
  // keyboard toggle is used because the "Refreshing" toast covers the drawer
  // header until it auto-dismisses.
  await page.getByRole("button", { name: /^Unread/ }).click();
  await expect(
    page.getByRole("button", { name: `Unread ${rssFeed.itemCount}` }),
  ).toBeVisible();

  await page.keyboard.press("j");
  const drawer = page.getByRole("dialog", { name: "RSS item four" });
  await expect(drawer).toBeVisible();
  await page.keyboard.press("m");
  await expect(
    drawer.getByRole("button", { name: "Mark as unread" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();

  const grayedRow = page.getByRole("heading", { name: "RSS item four" });
  await expect(grayedRow).toBeVisible();
  await expect(
    page.getByRole("button", { name: `Unread ${rssFeed.itemCount - 1}` }),
  ).toBeVisible();

  // The pull lands while this unread list is being viewed: the sidebar count
  // grows to include the new item, proving the pull was observed and the
  // invalidation ran. Refetching the viewed list here would drop the pinned
  // row, so it must stay grayed.
  held.release();
  await expect(
    page.getByRole("button", {
      name: `Unread ${refreshedRssFeed.itemCount - 1}`,
    }),
  ).toBeVisible({ timeout: pullTimeoutMs });
  await expect(grayedRow).toBeVisible();

  // Leaving the list commits the read marking and refreshes the list: the read
  // row is gone and the article published by the pull is there.
  await page.getByRole("tab", { name: "All" }).click();
  await page.getByRole("tab", { name: "Unread" }).click();
  await expect(grayedRow).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: refreshedRssFeed.newItemTitle }),
  ).toBeVisible();
  await expect(page.getByRole("heading", { level: 3 })).toHaveCount(
    refreshedRssFeed.itemCount - 1,
  );
});
