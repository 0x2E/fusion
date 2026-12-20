import { expect, firstPageSize, pullTimeoutMs, test } from "../fixtures/app";
import { orderedFeed, orderedFeedTitles } from "../fixtures/feeds";

test("keeps the chosen page size and auto mark-as-read after a reload", async ({
  page,
  api,
  seedFeed,
}) => {
  await seedFeed({ fixture: orderedFeed, name: "Ordered Fixture" });
  await page.goto("/unread");
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  const titles = main.getByRole("heading", { level: 3 });
  await expect(titles).toHaveCount(firstPageSize);

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings).toBeVisible();
  const pageSizeSelect = settings.getByRole("combobox", {
    name: "Articles per load",
  });
  const autoMarkReadSelect = settings.getByRole("combobox", {
    name: "Mark as read automatically",
  });
  await pageSizeSelect.click();
  await page.getByRole("option", { name: "20", exact: true }).click();
  await autoMarkReadSelect.click();
  await page.getByRole("option", { name: "Off", exact: true }).click();
  await settings.getByRole("button", { name: "Close" }).click();
  await expect(settings).toBeHidden();

  // Wait for the save to reach the server; otherwise the reload below would
  // only prove this tab's local cache survived.
  await expect
    .poll(
      async () => {
        const { article_page_size, auto_mark_read } = await api.getSettings();
        return { article_page_size, auto_mark_read };
      },
      { timeout: pullTimeoutMs },
    )
    .toEqual({ article_page_size: 20, auto_mark_read: "off" });

  // The new page size loads the eleventh item without a "load more".
  await page.reload();
  await expect(titles).toHaveText([...orderedFeedTitles].reverse());

  await page.getByRole("button", { name: "Settings" }).click();
  await expect(settings).toBeVisible();
  await expect(pageSizeSelect).toHaveText(/20/);
  await expect(autoMarkReadSelect).toHaveText(/Off/);
  await settings.getByRole("button", { name: "Close" }).click();
  await expect(settings).toBeHidden();

  // With auto mark-as-read off, opening an article leaves it unread.
  const title = orderedFeedTitles[0];
  await main.getByRole("heading", { name: title, exact: true }).click();
  const drawer = page.getByRole("dialog", { name: title, exact: true });
  await expect(
    drawer.getByRole("button", { name: "Mark as read", exact: true }),
  ).toBeVisible();
  await drawer.getByRole("button", { name: "Cancel" }).click();
  await expect(drawer).toBeHidden();
  await expect(
    sidebar.getByRole("button", {
      name: `Unread ${orderedFeed.itemCount}`,
      exact: true,
    }),
  ).toBeVisible();
});
