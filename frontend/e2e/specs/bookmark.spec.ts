import { expect, test } from "../fixtures/app";
import { rssFeed, sharedLinkFeed } from "../fixtures/feeds";

test("stars an article into the bookmarks view and removes it again", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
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

  // Star the article from the second feed; the shared link must star the
  // matching article in the first feed as well.
  await page.getByRole("heading", { name: "Shared link item" }).click();
  const sharedDrawer = page.getByRole("dialog", { name: "Shared link item" });
  await sharedDrawer
    .getByRole("button", { name: "Star", exact: true })
    .click();
  await expect(
    sharedDrawer.getByRole("button", { name: "Unstar", exact: true }),
  ).toBeVisible();
  await sharedDrawer.getByRole("button", { name: "Cancel" }).click();
  await expect(sharedDrawer).toBeHidden();
  await expect(page.getByRole("button", { name: "Starred 1" })).toBeVisible();

  await page.getByRole("heading", { name: "RSS item one" }).click();
  const rssDrawer = page.getByRole("dialog", { name: "RSS item one" });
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
  await expect(page.getByRole("button", { name: "Starred 0" })).toBeVisible();

  await page.getByRole("heading", { name: "Shared link item" }).click();
  const clearedDrawer = page.getByRole("dialog", { name: "Shared link item" });
  await expect(
    clearedDrawer.getByRole("button", { name: "Star", exact: true }),
  ).toBeVisible();
});
