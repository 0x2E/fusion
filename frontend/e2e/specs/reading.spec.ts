import { expect, test, type Api, type FeedServer } from "../fixtures/app";
import type { Feed } from "../../src/lib/api/types";

const seedTimeoutMs = 20_000;

// Seeds the shared RSS fixture (4 items, one of them with unsafe HTML) and
// waits for its initial pull to land.
async function seedFeed(api: Api, feedServer: FeedServer): Promise<Feed> {
  const group = await api.createGroup("Reading");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "RSS Fixture",
    link: feedServer.url("/rss.xml"),
  });
  await expect
    .poll(() => api.listItems(feed.id), { timeout: seedTimeoutMs })
    .toHaveLength(4);
  return feed;
}

async function isUnread(
  api: Api,
  feedId: number,
  guid: string,
): Promise<boolean | undefined> {
  const items = await api.listItems(feedId);
  return items.find((item) => item.guid === guid)?.unread;
}

test("renders an article's HTML content in the drawer", async ({
  page,
  api,
  feedServer,
}) => {
  await seedFeed(api, feedServer);
  await page.goto("/unread");

  await page.getByRole("heading", { name: "RSS item one" }).click();

  const drawer = page.getByRole("dialog", { name: "RSS item one" });
  await expect(
    drawer.getByRole("heading", { level: 1, name: "RSS item one" }),
  ).toBeVisible();
  await expect(
    drawer.getByText("Plain HTML content for the first item."),
  ).toBeVisible();
  // The <strong> element survived sanitization: had the markup been escaped,
  // no element would carry exactly the text "HTML".
  await expect(drawer.getByText("HTML", { exact: true })).toBeVisible();
});

test("strips scripts out of article content", async ({
  page,
  api,
  feedServer,
}) => {
  await seedFeed(api, feedServer);
  await page.goto("/unread");

  await page.getByRole("heading", { name: "RSS item with unsafe HTML" }).click();

  const drawer = page.getByRole("dialog", {
    name: "RSS item with unsafe HTML",
  });
  await expect(
    drawer.getByRole("heading", {
      level: 1,
      name: "RSS item with unsafe HTML",
    }),
  ).toBeVisible();
  await expect(drawer.getByText("Unsafe markup follows.")).toBeVisible();
  // The sanitizer drops the script node entirely; the DOM check is the
  // load-bearing one (scripts injected through innerHTML never execute, so
  // the window check only guards against a future render-path change).
  await expect(page.getByText("window.__e2eXss")).toHaveCount(0);
  expect(
    await drawer.evaluate((element) => element.innerHTML.includes("<script")),
  ).toBe(false);
  expect(
    await page.evaluate(
      () => (window as unknown as { __e2eXss?: boolean }).__e2eXss,
    ),
  ).toBeUndefined();
});

test("toggles read state from the drawer and updates the unread count", async ({
  page,
  api,
  feedServer,
}) => {
  const feed = await seedFeed(api, feedServer);
  await page.goto("/unread");

  await expect(page.getByRole("button", { name: "Unread 4" })).toBeVisible();

  await page.getByRole("heading", { name: "RSS item four" }).click();
  let drawer = page.getByRole("dialog", { name: "RSS item four" });

  await drawer.getByRole("button", { name: "Mark as read" }).click();
  await expect(
    drawer.getByRole("button", { name: "Mark as unread" }),
  ).toBeVisible();
  await expect.poll(() => isUnread(api, feed.id, "rss-item-four")).toBe(false);

  // The background is not in the accessibility tree while the drawer is open.
  await drawer.getByRole("button", { name: "Cancel" }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByRole("button", { name: "Unread 3" })).toBeVisible();

  await page.getByRole("heading", { name: "RSS item four" }).click();
  drawer = page.getByRole("dialog", { name: "RSS item four" });
  await drawer.getByRole("button", { name: "Mark as unread" }).click();
  await expect(
    drawer.getByRole("button", { name: "Mark as read" }),
  ).toBeVisible();
  await expect.poll(() => isUnread(api, feed.id, "rss-item-four")).toBe(true);

  await drawer.getByRole("button", { name: "Cancel" }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByRole("button", { name: "Unread 4" })).toBeVisible();
});

test("keeps a just-read article in the unread view until the list identity changes", async ({
  page,
  api,
  feedServer,
}) => {
  await seedFeed(api, feedServer);
  await page.goto("/unread");

  await page.getByRole("heading", { name: "RSS item two" }).click();
  const drawer = page.getByRole("dialog", { name: "RSS item two" });
  await drawer.getByRole("button", { name: "Mark as read" }).click();
  await expect(
    drawer.getByRole("button", { name: "Mark as unread" }),
  ).toBeVisible();
  await drawer.getByRole("button", { name: "Cancel" }).click();
  await expect(drawer).toBeHidden();

  // Pinned for this unread list: the row stays grayed in place, and its quick
  // action already offers the undo.
  const row = page.getByRole("button", { name: /^RSS item two/ });
  await expect(row).toBeVisible();
  await row.hover();
  await expect(row.getByRole("button", { name: "Mark as unread" })).toBeVisible();

  // Leaving the list identity commits the read marking, so returning to the
  // same unread view no longer shows the row.
  await page.getByRole("tab", { name: "All" }).click();
  await expect(
    page.getByRole("heading", { name: "RSS item two" }),
  ).toBeVisible();
  await page.getByRole("tab", { name: "Unread" }).click();
  await expect(
    page.getByRole("heading", { name: "RSS item two" }),
  ).toHaveCount(0);
  await expect(page.getByRole("heading", { name: /^RSS item/ })).toHaveCount(3);

  // The all view still shows it, so the marking remains undoable.
  await page.getByRole("tab", { name: "All" }).click();
  await expect(
    page.getByRole("heading", { name: "RSS item two" }),
  ).toBeVisible();
});
