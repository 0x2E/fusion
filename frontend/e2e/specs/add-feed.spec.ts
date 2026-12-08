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
