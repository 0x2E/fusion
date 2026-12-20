import { expect, pullTimeoutMs, test } from "../fixtures/app";
import { atomFeed, rssFeed } from "../fixtures/feeds";

// The unread-only sidebar filter hides feeds with nothing unread and groups
// whose feeds are all read, while the feed the user is reading stays in place
// until they navigate away.

test("hides read feeds and groups in the sidebar, except the feed being viewed", async ({
  page,
  api,
  seedFeed,
}) => {
  await seedFeed({
    fixture: rssFeed,
    name: "RSS Fixture",
    groupName: "Reading",
  });
  const archive = await seedFeed({
    fixture: atomFeed,
    name: "Atom Fixture",
    groupName: "Archive",
  });

  // The Archive feed is fully read before the filter is turned on.
  await api.markItemsRead(
    (await api.listItems(archive.feed.id)).map((item) => item.id),
  );

  const sidebar = page.getByRole("complementary");
  await page.goto("/all");
  // The exact name carries no unread count: the feed is fully read.
  await expect(
    sidebar.getByRole("button", { name: "Atom Fixture", exact: true }),
  ).toBeVisible();

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings).toBeVisible();
  const unreadFilter = settings.getByRole("switch", {
    name: "Show only feeds with unread articles",
  });
  await unreadFilter.click();
  await expect(unreadFilter).toBeChecked();
  await settings.getByRole("button", { name: "Close" }).click();
  await expect(settings).toBeHidden();

  // The fully read feed and its emptied group disappear; the feed and group
  // that still have unread articles stay.
  await expect(
    sidebar.getByRole("button", { name: /^Atom Fixture/ }),
  ).toHaveCount(0);
  await expect(sidebar.getByRole("button", { name: /^Archive/ })).toHaveCount(
    0,
  );
  await expect(
    sidebar.getByRole("button", { name: /^RSS Fixture/ }),
  ).toBeVisible();
  await expect(sidebar.getByRole("button", { name: /^Reading/ })).toBeVisible();

  // The filter is a synced preference: once it reached the server, a reload
  // applies it from the stored setting instead of this tab's state.
  await expect
    .poll(async () => (await api.getSettings()).show_only_unread_feeds, {
      timeout: pullTimeoutMs,
    })
    .toBe(true);
  await page.reload();
  await expect(
    sidebar.getByRole("button", { name: /^RSS Fixture/ }),
  ).toBeVisible();
  await expect(
    sidebar.getByRole("button", { name: /^Atom Fixture/ }),
  ).toHaveCount(0);
  await expect(sidebar.getByRole("button", { name: /^Archive/ })).toHaveCount(
    0,
  );

  // Reading the open feed's last unread article leaves its row in place...
  await sidebar.getByRole("button", { name: /^RSS Fixture/ }).click();
  await page.getByRole("button", { name: "Mark loaded as read" }).click();
  await expect(
    sidebar.getByRole("button", { name: "RSS Fixture", exact: true }),
  ).toBeVisible();
  await expect(sidebar.getByRole("button", { name: /^Reading/ })).toBeVisible();

  // ...and navigating away drops it, because it has no unread articles left.
  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(
    sidebar.getByRole("button", { name: /^RSS Fixture/ }),
  ).toHaveCount(0);
  await expect(
    sidebar.getByRole("button", { name: /^Reading/ }),
  ).toHaveCount(0);
});
