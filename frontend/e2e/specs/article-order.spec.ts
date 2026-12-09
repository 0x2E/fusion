import { expect, pullTimeoutMs, test } from "../fixtures/app";
import { orderedFeed, orderedFeedTitles } from "../fixtures/feeds";

// The default "Articles per load" is ten, so the eleventh fixture item is only
// reachable through load-more; the chosen order must hold across that page
// boundary without repeats.

const firstPageSize = 10;
const newestFirst = [...orderedFeedTitles].reverse();
const newestFirstPage = newestFirst.slice(0, firstPageSize);
const oldestFirstPage = orderedFeedTitles.slice(0, firstPageSize);

test("switches to oldest first across pages and keeps the order after a reload", async ({
  page,
  api,
  seedFeed,
}) => {
  await seedFeed({ fixture: orderedFeed, name: "Ordered Fixture" });
  await page.goto("/all");

  const titles = page.getByRole("main").getByRole("heading", { level: 3 });
  const sortOrder = page.getByRole("combobox", { name: "Sort order" });

  // Newest first is the default, so the list starts from the latest item.
  await expect(sortOrder).toContainText("Newest");
  await expect(titles).toHaveText(newestFirstPage);

  // Switching to oldest reverses the list and starts from the oldest item.
  await sortOrder.click();
  await page.getByRole("option", { name: "Oldest" }).click();
  await expect(sortOrder).toContainText("Oldest");
  await expect(titles).toHaveText(oldestFirstPage);

  // The next page continues in the same direction: all eleven titles in order
  // means the page boundary neither repeats nor skips an article.
  await page.getByRole("button", { name: "Load more" }).click();
  await expect(titles).toHaveText(orderedFeedTitles);

  // The order is a synced preference, so wait for the save before reloading;
  // otherwise this would only prove the local cache survived.
  await expect
    .poll(
      async () => {
        const response = await api.request.get("/api/settings");
        const body = (await response.json()) as {
          data: { article_order: string | null };
        };
        return body.data.article_order;
      },
      { timeout: pullTimeoutMs },
    )
    .toBe("oldest");

  await page.reload();
  await expect(sortOrder).toContainText("Oldest");
  await expect(titles).toHaveText(oldestFirstPage);
});
