import { expect, test, type Api } from "../fixtures/app";
import type { Feed } from "../../src/lib/api/types";

const seedTimeoutMs = 20_000;

test("subscribes to a feed through the add feed dialog", async ({
  page,
  api,
  feedServer,
}) => {
  const feedName = "Local RSS";
  const feedURL = feedServer.url("/rss.xml");

  await page.goto("/feeds");
  await expect(
    page.getByRole("heading", { name: "Manage Feeds" }),
  ).toBeVisible();

  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(feedURL);
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Add Feed" }).click();

  // The dialog only closes after the create request succeeds.
  await expect(dialog).toBeHidden();

  const feed = await findFeed(api, feedName);
  await expect
    .poll(() => api.listItems(feed.id), { timeout: seedTimeoutMs })
    .toHaveLength(4);

  // The new subscription shows up in the sidebar and lists its articles.
  const sidebarFeed = page.getByRole("button", { name: feedName });
  await expect(sidebarFeed).toBeVisible();
  await sidebarFeed.click();

  await expect(page).toHaveURL(new RegExp(`/feeds/${feed.id}/unread$`));
  await expect(
    page.getByRole("heading", { level: 2, name: feedName }),
  ).toBeVisible();
  await expect(page.getByRole("heading", { name: /^RSS item/ })).toHaveCount(4);
});

test("updates the new feed's counts once its first pull finishes", async ({
  page,
  feedServer,
}) => {
  const feedName = "Slow RSS";
  const slowPullDelayMs = 3_000;
  // Delay the origin before subscribing: both the feed discovery and the
  // initial background pull wait on it, so the create response always lands
  // before any article exists.
  feedServer.setDelay("/rss.xml", slowPullDelayMs);

  await page.goto("/feeds");
  await expect(
    page.getByRole("heading", { name: "Manage Feeds" }),
  ).toBeVisible();

  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(
    feedServer.url("/rss.xml"),
  );
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Add Feed" }).click();
  // Feed discovery waits out the delayed origin before the create request.
  await expect(dialog).toBeHidden({ timeout: 15_000 });

  // The feed is listed before its first pull; its counts must move on their
  // own when the pull lands, without a reload or another mutation.
  const main = page.getByRole("main");
  await expect(main.getByText(feedName)).toBeVisible();
  await expect(main.getByText("0 articles")).toBeVisible();
  await expect(main.getByText("4 articles")).toBeVisible({ timeout: 15_000 });

  // Opening the feed after the observed pull shows its articles.
  await page
    .getByRole("complementary")
    .getByRole("button", { name: feedName })
    .click();
  await expect(page.getByRole("heading", { name: /^RSS item/ })).toHaveCount(4);
});

async function findFeed(api: Api, name: string): Promise<Feed> {
  let feed: Feed | undefined;
  await expect
    .poll(
      async () => {
        const response = await api.request.get("/api/feeds");
        const body = (await response.json()) as { data: Feed[] };
        feed = body.data.find((candidate) => candidate.name === name);
        return feed?.id;
      },
      { timeout: seedTimeoutMs },
    )
    .toBeDefined();
  if (!feed) {
    throw new Error(`feed ${name} was not created`);
  }
  return feed;
}
