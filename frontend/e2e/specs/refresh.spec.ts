import { readFile } from "node:fs/promises";
import { expect, test, type Api, type FeedServer } from "../fixtures/app";
import type { Feed } from "../../src/lib/api/types";
import type { Page } from "@playwright/test";

const updatedFeed = new URL(
  "../fixtures/feeds/refresh-updated.xml",
  import.meta.url,
);

const seedTimeoutMs = 20_000;
const pullTimeoutMs = 15_000;

// A slow origin makes the bug deterministic: the refresh endpoint answers 202
// before the pull lands, so a list refetched on the response caches pre-pull
// data for the entire staleTime window. The delay also has to leave enough
// time to return to the article list before the pull lands, or the test would
// refetch post-pull data by accident and would not exercise the bug.
const slowPullDelayMs = 6_000;
// The undo flow needs a few interactions after the refresh is triggered, so
// its pull stays in flight long enough for the pin to exist before it lands.
const slowPullForUndoDelayMs = 6_000;

async function seedFeed(
  api: Api,
  feedServer: FeedServer,
): Promise<Feed> {
  const group = await api.createGroup("Refresh");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "Refresh Feed",
    link: feedServer.url("/rss.xml"),
  });
  // Seeding only: the assertions that follow go through the UI.
  await expect
    .poll(async () => (await api.listItems(feed.id)).length, {
      timeout: seedTimeoutMs,
    })
    .toBe(4);
  return feed;
}

async function startRefreshAll(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Manage Feeds" }).click();
  await page.getByRole("button", { name: "Refresh All" }).click();

  const confirm = page.getByRole("dialog", { name: "Refresh All Feeds" });
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Refresh" }).click();
  await expect(confirm).toBeHidden();
}

async function lastCheckedAt(api: Api, feedId: number): Promise<number> {
  const response = await api.request.get("/api/feeds");
  const body = (await response.json()) as { data: Feed[] };
  return (
    body.data.find((feed) => feed.id === feedId)?.fetch_state.last_checked_at ??
    0
  );
}

test("lists articles published after a refresh once the background pull finishes", async ({
  page,
  api,
  feedServer,
}) => {
  await seedFeed(api, feedServer);

  await page.goto("/all");
  const main = page.getByRole("main");
  await expect(main.getByText("RSS item one")).toBeVisible();

  feedServer.setContent("/rss.xml", await readFile(updatedFeed, "utf8"));
  feedServer.setDelay("/rss.xml", slowPullDelayMs);

  await startRefreshAll(page);

  // Return to the list before the pull lands: it must update on its own when
  // the pull does, instead of waiting out the staleTime window.
  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(main.getByText("RSS item one")).toBeVisible();
  await expect(main.getByText("Refresh item five")).toBeVisible({
    timeout: pullTimeoutMs,
  });
});

test("waits for its own pull when another pull updated the server after the list was cached", async ({
  page,
  api,
  feedServer,
}) => {
  const feed = await seedFeed(api, feedServer);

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
      { timeout: 5_000 },
    )
    .toBeGreaterThan(0);
  const scheduledCheck = await lastCheckedAt(api, feed.id);
  await api.refreshFeed(feed.id);
  await expect
    .poll(() => lastCheckedAt(api, feed.id), { timeout: 10_000 })
    .not.toBe(scheduledCheck);

  feedServer.setContent("/rss.xml", await readFile(updatedFeed, "utf8"));
  feedServer.setDelay("/rss.xml", slowPullDelayMs);
  await startRefreshAll(page);

  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(main.getByText("RSS item one")).toBeVisible();
  await expect(main.getByText("Refresh item five")).toBeVisible({
    timeout: pullTimeoutMs,
  });
});

test("keeps a just-read article in the unread view when a background pull finishes", async ({
  page,
  api,
  feedServer,
}) => {
  await seedFeed(api, feedServer);

  await page.goto("/unread");
  await expect(page.getByRole("button", { name: "Unread 4" })).toBeVisible();

  feedServer.setContent("/rss.xml", await readFile(updatedFeed, "utf8"));
  feedServer.setDelay("/rss.xml", slowPullForUndoDelayMs);
  await startRefreshAll(page);

  // Come back to the unread list while the pull is still running, then mark an
  // article read: the row stays grayed as the in-place undo affordance. The
  // keyboard toggle is used because the "Refreshing" toast covers the drawer
  // header until it auto-dismisses.
  await page.getByRole("button", { name: /^Unread/ }).click();
  await expect(page.getByRole("button", { name: "Unread 4" })).toBeVisible();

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
  await expect(page.getByRole("button", { name: "Unread 3" })).toBeVisible();

  // The pull lands while this unread list is being viewed: the sidebar count
  // grows to include the new item, proving the pull was observed and the
  // invalidation ran. Refetching the viewed list here would drop the pinned
  // row, so it must stay grayed.
  await expect(page.getByRole("button", { name: "Unread 4" })).toBeVisible({
    timeout: pullTimeoutMs,
  });
  await expect(grayedRow).toBeVisible();

  // Leaving the list commits the read marking and refreshes the list: the read
  // row is gone and the article published by the pull is there.
  await page.getByRole("tab", { name: "All" }).click();
  await page.getByRole("tab", { name: "Unread" }).click();
  await expect(grayedRow).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Refresh item five" }),
  ).toBeVisible();
  await expect(page.getByRole("heading", { level: 3 })).toHaveCount(4);
});
