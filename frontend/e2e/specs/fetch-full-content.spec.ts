import { expect, test } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

test("toggles full-content fetching in the edit feed dialog and keeps it after a reload", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "Fixture Feed" });

  await page.goto("/feeds");
  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Edit Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(dialog).toBeVisible();
  const fullContent = dialog.getByRole("switch", {
    name: "Fetch Full Content",
  });
  await expect(fullContent).not.toBeChecked();
  await fullContent.click();
  await expect(fullContent).toBeChecked();

  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();

  // A fresh page load proves the option came back from the server instead of
  // lingering in the client's cache.
  await page.reload();
  await main.getByRole("button", { name: "Edit Feed" }).click();
  const reopened = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(reopened).toBeVisible();
  await expect(
    reopened.getByRole("switch", { name: "Fetch Full Content" }),
  ).toBeChecked();
  await expect(
    reopened.getByText("Fetches the full article for new articles only"),
  ).toBeVisible();
});
