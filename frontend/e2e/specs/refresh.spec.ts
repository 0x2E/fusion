import { readFile } from "node:fs/promises";
import { expect, test } from "../fixtures/app";

const updatedFeed = new URL(
  "../fixtures/feeds/refresh-updated.xml",
  import.meta.url,
);

test("refreshing feeds lists the items published since the first pull", async ({
  page,
  api,
  feedServer,
}) => {
  const group = await api.createGroup("Refresh");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "Refresh Feed",
    link: feedServer.url("/rss.xml"),
  });
  // The initial pull runs in the background, so wait for the articles the
  // refreshed content is compared against.
  await expect
    .poll(async () => (await api.listItems(feed.id)).length, { timeout: 15_000 })
    .toBe(4);

  await page.goto("/all");
  const main = page.getByRole("main");
  await expect(main.getByText("RSS item one")).toBeVisible();

  feedServer.setContent("/rss.xml", await readFile(updatedFeed, "utf8"));

  await page.getByRole("button", { name: "Manage Feeds" }).click();
  await page.getByRole("button", { name: "Refresh All" }).click();

  const confirm = page.getByRole("dialog", { name: "Refresh All Feeds" });
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Refresh" }).click();
  await expect(confirm).toBeHidden();

  // The endpoint answers 202 and pulls in the background, so wait for the
  // stored item: the assertion below is about the article list picking up the
  // refreshed feed, not about how fast the pull finishes.
  await expect
    .poll(
      async () => (await api.listItems(feed.id)).map((item) => item.title),
      { timeout: 15_000 },
    )
    .toContain("Refresh item five");

  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(main.getByText("Refresh item five")).toBeVisible();
});
