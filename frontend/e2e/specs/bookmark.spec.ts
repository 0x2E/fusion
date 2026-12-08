import { expect, test, type Api, type FeedServer } from "../fixtures/app";

const seedTimeoutMs = 20_000;

async function seedFeed(api: Api, feedServer: FeedServer): Promise<void> {
  const group = await api.createGroup("Reading");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "RSS Fixture",
    link: feedServer.url("/rss.xml"),
  });
  await expect
    .poll(() => api.listItems(feed.id), { timeout: seedTimeoutMs })
    .toHaveLength(4);
}

test("stars an article into the bookmarks view and removes it again", async ({
  page,
  api,
  feedServer,
}) => {
  await seedFeed(api, feedServer);
  await page.goto("/unread");

  await page.getByRole("heading", { name: "RSS item one" }).click();
  const drawer = page.getByRole("dialog", { name: "RSS item one" });
  await drawer.getByRole("button", { name: "Star", exact: true }).click();
  await expect(
    drawer.getByRole("button", { name: "Unstar", exact: true }),
  ).toBeVisible();
  // The background is not in the accessibility tree while the drawer is open.
  await drawer.getByRole("button", { name: "Cancel" }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByRole("button", { name: "Starred 1" })).toBeVisible();

  // The bookmark shows up in the starred view.
  await page.getByRole("button", { name: "Starred 1" }).click();
  await expect(page).toHaveURL(/\/starred$/);
  await expect(
    page.getByRole("heading", { name: "RSS item one" }),
  ).toBeVisible();

  // Unstarring from the starred view removes it from the list.
  await page.getByRole("heading", { name: "RSS item one" }).click();
  const starredDrawer = page.getByRole("dialog", { name: "RSS item one" });
  await starredDrawer
    .getByRole("button", { name: "Unstar", exact: true })
    .click();
  await starredDrawer.getByRole("button", { name: "Cancel" }).click();
  await expect(starredDrawer).toBeHidden();
  await expect(page.getByRole("button", { name: "Starred 0" })).toBeVisible();

  await expect(
    page.getByRole("heading", { name: "RSS item one" }),
  ).toHaveCount(0);
  await expect(page.getByText("No articles found")).toBeVisible();
});
