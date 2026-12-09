import { expect, test } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

test("opens search with its keyboard shortcut and opens a result", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "Search Feed", groupName: "Search" });

  await page.goto("/all");
  await expect(page.getByRole("main").getByText("RSS item one")).toBeVisible();

  await page.keyboard.press("Control+k");

  const dialog = page.getByRole("dialog", { name: "Search" });
  await expect(dialog).toBeVisible();
  await dialog
    .getByRole("combobox", { name: "Search feeds and articles..." })
    .fill("item two");

  const result = dialog.getByRole("option", { name: /RSS item two/ });
  await expect(result).toBeVisible();
  await expect(dialog.getByRole("option", { name: /RSS item one/ })).toBeHidden();

  await result.click();
  await expect(dialog).toBeHidden();

  const article = page.getByRole("dialog", { name: "RSS item two" });
  await expect(article).toBeVisible();
  await expect(
    article.getByRole("heading", { level: 1, name: "RSS item two" }),
  ).toBeVisible();
  await expect(
    article.getByText("Plain text content for the second item."),
  ).toBeVisible();
});
