import { expect, test, type Page } from "../fixtures/app";
import { rssFeed, rssItems, sharedLinkFeed } from "../fixtures/feeds";

async function starFromDrawer(page: Page, title: string): Promise<void> {
  await page.getByRole("main").getByRole("heading", { name: title }).click();
  const drawer = page.getByRole("dialog", { name: title });
  await drawer.getByRole("button", { name: "Star", exact: true }).click();
  await expect(
    drawer.getByRole("button", { name: "Unstar", exact: true }),
  ).toBeVisible();
  // The background is not in the accessibility tree while the drawer is open.
  await drawer.getByRole("button", { name: "Cancel" }).click();
  await expect(drawer).toBeHidden();
}

test("stars an article into the bookmarks view, keeps it after a reload, and removes it again", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/unread");
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");

  await starFromDrawer(page, rssItems.one.title);
  await expect(sidebar.getByRole("button", { name: "Starred 1" })).toBeVisible();

  // The bookmark shows up in the starred view and survives a reload.
  await sidebar.getByRole("button", { name: "Starred 1" }).click();
  await expect(page).toHaveURL(/\/starred$/);
  await page.reload();
  await expect(
    main.getByRole("heading", { name: rssItems.one.title }),
  ).toBeVisible();
  await expect(sidebar.getByRole("button", { name: "Starred 1" })).toBeVisible();

  // Unstarring from the starred view removes it from the list.
  await main.getByRole("heading", { name: rssItems.one.title }).click();
  const starredDrawer = page.getByRole("dialog", { name: rssItems.one.title });
  await starredDrawer
    .getByRole("button", { name: "Unstar", exact: true })
    .click();
  await starredDrawer.getByRole("button", { name: "Cancel" }).click();
  await expect(starredDrawer).toBeHidden();
  await expect(sidebar.getByRole("button", { name: "Starred 0" })).toBeVisible();

  await expect(
    main.getByRole("heading", { name: rssItems.one.title }),
  ).toHaveCount(0);
  await expect(main.getByText("No articles found")).toBeVisible();
});

// Unsubscribing deletes the feed's articles but a bookmark keeps its own copy
// of the title and content, so the starred view must still open and remove it.
test("opens and removes a bookmark whose feed was unsubscribed", async ({
  page,
  api,
  seedFeed,
}) => {
  const { feed } = await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/unread");
  await starFromDrawer(page, rssItems.one.title);

  const response = await api.request.delete(`/api/feeds/${feed.id}`);
  expect(response.ok()).toBe(true);

  await page.goto("/starred");
  await page.reload();
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  await expect(sidebar.getByRole("button", { name: "Starred 1" })).toBeVisible();
  await main.getByRole("heading", { name: rssItems.one.title }).click();

  const drawer = page.getByRole("dialog", { name: rssItems.one.title });
  await expect(
    drawer.getByRole("heading", { level: 1, name: rssItems.one.title }),
  ).toBeVisible();
  await expect(
    drawer.getByText("Plain HTML content for the first item."),
  ).toBeVisible();

  // With the bookmark gone the drawer has no article left to show and closes
  // itself instead of staying open as an empty modal.
  await drawer.getByRole("button", { name: "Unstar", exact: true }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(sidebar.getByRole("button", { name: "Starred 0" })).toBeVisible();
  await expect(
    main.getByRole("heading", { name: rssItems.one.title }),
  ).toHaveCount(0);
});

test("stars the same link from two feeds and unstarring one clears both", async ({
  page,
  seedFeed,
}) => {
  const rss = await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await seedFeed({
    fixture: sharedLinkFeed,
    name: "Shared Link Fixture",
    group: rss.group,
  });
  await page.goto("/all");
  const sidebar = page.getByRole("complementary");
  const main = page.getByRole("main");

  // Star the article from the second feed; the shared link must star the
  // matching article in the first feed as well.
  await main.getByRole("heading", { name: "Shared link item" }).click();
  const sharedDrawer = page.getByRole("dialog", { name: "Shared link item" });
  await sharedDrawer
    .getByRole("button", { name: "Star", exact: true })
    .click();
  await expect(
    sharedDrawer.getByRole("button", { name: "Unstar", exact: true }),
  ).toBeVisible();
  await sharedDrawer.getByRole("button", { name: "Cancel" }).click();
  await expect(sharedDrawer).toBeHidden();
  await expect(sidebar.getByRole("button", { name: "Starred 1" })).toBeVisible();

  await main.getByRole("heading", { name: rssItems.one.title }).click();
  const rssDrawer = page.getByRole("dialog", { name: rssItems.one.title });
  await expect(
    rssDrawer.getByRole("button", { name: "Unstar", exact: true }),
  ).toBeVisible();

  // Unstarring from either item removes the shared bookmark, clearing both.
  await rssDrawer
    .getByRole("button", { name: "Unstar", exact: true })
    .click();
  await expect(
    rssDrawer.getByRole("button", { name: "Star", exact: true }),
  ).toBeVisible();
  await rssDrawer.getByRole("button", { name: "Cancel" }).click();
  await expect(rssDrawer).toBeHidden();
  await expect(sidebar.getByRole("button", { name: "Starred 0" })).toBeVisible();

  await main.getByRole("heading", { name: "Shared link item" }).click();
  const clearedDrawer = page.getByRole("dialog", { name: "Shared link item" });
  await expect(
    clearedDrawer.getByRole("button", { name: "Star", exact: true }),
  ).toBeVisible();
});
