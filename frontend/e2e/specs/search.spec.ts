import { expect, test } from "../fixtures/app";

test("opens search with its keyboard shortcut and opens a result", async ({
  page,
  api,
  feedServer,
}) => {
  const group = await api.createGroup("Search");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "Search Feed",
    link: feedServer.url("/rss.xml"),
  });
  await expect
    .poll(async () => (await api.listItems(feed.id)).length, { timeout: 15_000 })
    .toBe(4);

  await page.goto("/all");
  await expect(page.getByRole("main").getByText("RSS item one")).toBeVisible();

  await page.keyboard.press("Control+k");

  const dialog = page.getByRole("dialog", { name: "Search" });
  await expect(dialog).toBeVisible();
  // The search input is named by its placeholder only, so the dialog's single
  // combobox stands in for it.
  await dialog.getByRole("combobox").fill("item two");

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
