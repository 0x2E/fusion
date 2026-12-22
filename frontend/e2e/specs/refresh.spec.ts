import {
  expect,
  lastCheckedAt,
  pullTimeoutMs,
  test,
  waitPastBaseline,
  type Page,
} from "../fixtures/app";
import {
  readRefreshedRssFeed,
  refreshedRssFeed,
  rssFeed,
  rssItems,
} from "../fixtures/feeds";

async function startRefreshAll(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Manage Feeds" }).click();
  await page.getByRole("button", { name: "Refresh All" }).click();

  const confirm = page.getByRole("dialog", { name: "Refresh All Feeds" });
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Refresh" }).click();
  await expect(confirm).toBeHidden();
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

  // Shortcuts act on the rendered list, so wait for it before pressing.
  await expect(
    page.getByRole("main").getByRole("heading", { name: rssItems.four.title }),
  ).toBeVisible();
  await page.keyboard.press("j");
  const drawer = page.getByRole("dialog", { name: rssItems.four.title });
  await expect(drawer).toBeVisible();
  await page.keyboard.press("m");
  await expect(
    drawer.getByRole("button", { name: "Mark as unread" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();

  const grayedRow = page.getByRole("heading", { name: rssItems.four.title });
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

test("refreshes only the feeds shown by the error filter", async ({
  page,
  api,
  feedServer,
  seedFeed,
}) => {
  const group = await api.createGroup("Refresh");
  await seedFeed({
    fixture: rssFeed,
    name: "Healthy Feed",
    group,
  });

  const errorPaths = ["/error-one.xml", "/error-two.xml"];
  const failingFeeds = await Promise.all(
    errorPaths.map((path, index) =>
      api.createFeed({
        groupId: group.id,
        name: `Failing Feed ${index + 1}`,
        link: feedServer.url(path),
      }),
    ),
  );

  await expect
    .poll(
      async () => {
        const feeds = await api.listFeeds();
        return failingFeeds.every((feed) => {
          const current = feeds.find((candidate) => candidate.id === feed.id);
          return Boolean(current?.fetch_state.last_error);
        });
      },
      { timeout: pullTimeoutMs },
    )
    .toBe(true);

  const healthyRequests = feedServer.requestCount(rssFeed.path);
  const failingRequests = new Map(
    errorPaths.map((path) => [path, feedServer.requestCount(path)]),
  );
  const baselines = await Promise.all(
    failingFeeds.map((feed) => waitPastBaseline(api, feed.id)),
  );

  await page.goto("/feeds");
  const main = page.getByRole("main");
  await expect(main.getByRole("button", { name: "Refresh All" })).toBeVisible();

  await main.getByRole("button", { name: "All Status" }).click();
  await page.getByRole("menuitem", { name: "Error" }).click();
  await expect(main.getByText("Healthy Feed")).toHaveCount(0);
  await expect(main.getByText("Failing Feed 1")).toBeVisible();
  await expect(main.getByText("Failing Feed 2")).toBeVisible();

  const refreshShown = main.getByRole("button", { name: "Refresh shown" });
  await expect(refreshShown).toBeVisible();
  await refreshShown.click();

  const confirm = page.getByRole("dialog", { name: "Refresh Shown Feeds" });
  await expect(confirm).toBeVisible();
  await expect(
    confirm.getByText(
      `This will refresh ${errorPaths.length} feeds. Continue?`,
    ),
  ).toBeVisible();
  await confirm.getByRole("button", { name: "Refresh" }).click();
  await expect(confirm).toBeHidden();

  for (const [index, path] of errorPaths.entries()) {
    await expect
      .poll(() => feedServer.requestCount(path), { timeout: pullTimeoutMs })
      .toBe((failingRequests.get(path) ?? 0) + 1);
    await expect
      .poll(() => lastCheckedAt(api, failingFeeds[index].id), {
        timeout: pullTimeoutMs,
      })
      .toBeGreaterThan(baselines[index]);
  }

  // The healthy feed is not among the shown error feeds, so it must not be
  // requested; the unfiltered label above still covers Refresh All.
  expect(feedServer.requestCount(rssFeed.path)).toBe(healthyRequests);
});

test("reports an overlapping shown-feeds refresh as in progress, not failed", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({
    fixture: rssFeed,
    name: "Overlap Feed",
    groupName: "Refresh",
  });

  // The backend's 409 for overlapping refreshes is covered by handler tests;
  // stub it here so the spec does not depend on racing two real refreshes.
  await page.route("**/api/feeds/refresh", async (route) => {
    await route.fulfill({
      status: 409,
      contentType: "application/json",
      body: JSON.stringify({ error: "refresh already in progress" }),
    });
  });

  await page.goto("/feeds");
  const main = page.getByRole("main");
  await main.getByPlaceholder("Search feeds...").fill("Overlap");
  await main.getByRole("button", { name: "Refresh shown" }).click();

  const confirm = page.getByRole("dialog", { name: "Refresh Shown Feeds" });
  await confirm.getByRole("button", { name: "Refresh" }).click();

  await expect(page.getByText("A refresh is already in progress")).toBeVisible();
  await expect(page.getByText("Failed to refresh feeds")).toHaveCount(0);
});
