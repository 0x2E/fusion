import { expect, test } from "../fixtures/app";
import { orderedFeed, rssFeed } from "../fixtures/feeds";

const phoneViewport = { width: 390, height: 844 };

test("blocks global shortcuts and search toggle behind a layout dialog", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();

  await page.keyboard.press("Control+k");
  await expect(page.getByRole("dialog", { name: "Search" })).toHaveCount(0);

  await page.keyboard.press("g");
  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/feeds$/);
  await expect(dialog).toBeVisible();

  // The dialog still handles Escape, and shortcuts work again once it closes.
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await page.keyboard.press("Control+k");
  const search = page.getByRole("dialog", { name: "Search" });
  await expect(search).toBeVisible();
  await page.keyboard.press("Control+k");
  await expect(search).toBeHidden();
  await page.keyboard.press("g");
  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/unread$/);
});

test("blocks global shortcuts behind a page-local confirmation dialog", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Refresh All" }).click();

  const dialog = page.getByRole("dialog", { name: "Refresh All Feeds" });
  await expect(dialog).toBeVisible();

  await page.keyboard.press("g");
  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/feeds$/);
  await expect(dialog).toBeVisible();
});

test("blocks article navigation behind a page-local confirmation dialog", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: orderedFeed, name: "Ordered Fixture" });
  await page.goto("/unread");

  await page.getByRole("button", { name: "Mark as read options" }).click();
  await page
    .getByRole("menuitem", { name: `Mark all as read (${orderedFeed.itemCount})` })
    .click();
  const dialog = page.getByRole("dialog", { name: "Mark all as read?" });
  await expect(dialog).toBeVisible();

  await page.keyboard.press("j");
  await expect(page).not.toHaveURL(/article=/);
  await expect(dialog).toBeVisible();
});

test("keeps row hover actions from covering the title at phone width", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.setViewportSize(phoneViewport);
  await page.goto("/unread");

  const row = page.getByRole("button", { name: /^RSS item four/ });
  const title = row.getByRole("heading", { name: "RSS item four" });
  await title.hover();

  for (const name of ["Mark as read", "Star"]) {
    const action = row.getByRole("button", {
      name,
      exact: true,
      includeHidden: true,
    });
    await expect(action).toHaveCount(1);
    await expect(action).toBeHidden();
  }
  // Phone-width rows hide hover actions because the mobile reader bar owns
  // the article actions, leaving the title uncovered.
  await expect(title).toBeVisible();
});

test("shows the platform shortcut in the search button and shortcuts dialog", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/unread");

  const modifier = /Mac|iPhone|iPad|iPod/i.test(
    await page.evaluate(() => navigator.platform),
  )
    ? "Cmd"
    : "Ctrl";
  const sidebar = page.getByRole("complementary");
  const searchButton = sidebar.getByRole("button", { name: /^Search/ });
  await expect(searchButton.getByText(`${modifier}+K / ?`)).toBeVisible();

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await settings.getByRole("button", { name: "View", exact: true }).click();

  const shortcuts = page.getByRole("dialog", { name: "Keyboard Shortcuts" });
  await expect(shortcuts.getByText(`${modifier}+K`, { exact: true })).toBeVisible();
  await expect(shortcuts.getByText(`${modifier}+,`, { exact: true })).toBeVisible();
});

test("keeps a collapsed sidebar group collapsed across article views", async ({
  page,
  seedFeed,
}) => {
  const { feed, group } = await seedFeed({
    fixture: rssFeed,
    name: "RSS Fixture",
  });
  await page.goto("/unread");

  const sidebar = page.getByRole("complementary");
  const feedButton = sidebar.getByRole("button", {
    name: /^RSS Fixture( \d+)?$/,
  });
  const groupToggle = sidebar.getByRole("button", {
    name: `Toggle group ${group.name} 1`,
    exact: true,
  });
  const groupButton = sidebar.getByRole("button", {
    name: new RegExp(`^${group.name}( \\d+)?$`),
  });

  await expect(feedButton).toBeVisible();
  await groupToggle.click();
  await expect(feedButton).toBeHidden();

  await groupButton.click();
  await expect(page).toHaveURL(new RegExp(`/groups/${group.id}/unread$`));
  await expect(feedButton).toBeHidden();

  await groupToggle.click();
  await expect(feedButton).toBeVisible();
  await feedButton.click();
  await expect(page).toHaveURL(new RegExp(`/feeds/${feed.id}/unread$`));

  await groupToggle.click();
  await expect(feedButton).toBeHidden();
  await sidebar.getByRole("button", { name: /^Unread( \d+)?$/ }).click();
  await expect(page).toHaveURL(/\/unread$/);
  await expect(feedButton).toBeHidden();
});

test.describe("phone", () => {
  test.use({ viewport: phoneViewport, hasTouch: true, isMobile: true });

  test("hides the keyboard hint in the mobile sidebar", async ({
    page,
    seedFeed,
  }) => {
    await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
    await page.goto("/unread");
    await page.getByRole("button", { name: "Navigation" }).click();

    const sidebar = page.getByRole("complementary");
    await expect(sidebar.getByRole("button", { name: /^Search/ })).toBeVisible();
    await expect(sidebar.getByText(/^(Cmd|Ctrl)\+K \/ \?$/)).toBeHidden();
  });
});
