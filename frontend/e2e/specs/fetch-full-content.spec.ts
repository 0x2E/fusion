import { expect, pullTimeoutMs, test } from "../fixtures/app";
import {
  fullContentArticleText,
  fullContentFeed,
  rssFeed,
} from "../fixtures/feeds";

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

test("adds a feed with full-content fetching on and stores the extracted article on its first pull", async ({
  page,
  feedServer,
}) => {
  await page.goto("/feeds");
  await expect(
    page.getByRole("heading", { name: "Manage Feeds" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();
  const fullContent = dialog.getByRole("switch", {
    name: "Fetch Full Content",
  });
  await expect(fullContent).not.toBeChecked();
  // A new feed fetches every item of its first pull, so the add dialog must
  // not carry the edit dialog's "new articles only" caveat.
  await expect(
    dialog.getByText("Fetches the full article from its original page"),
  ).toBeVisible();
  await expect(dialog.getByText(/new articles only/)).toHaveCount(0);
  await fullContent.click();
  await expect(fullContent).toBeChecked();

  await dialog
    .getByRole("textbox", { name: "Feed URL" })
    .fill(feedServer.url(fullContentFeed.path));
  await dialog
    .getByRole("textbox", { name: "Feed Name" })
    .fill("Full Content Feed");
  await dialog.getByRole("button", { name: "Add Feed" }).click();
  await expect(dialog).toBeHidden();

  // The first pull runs in the background; once the feed count updates the
  // article is stored with the page body instead of the feed excerpt.
  await expect(
    page.getByRole("main").getByText(`${fullContentFeed.itemCount} article`),
  ).toBeVisible({ timeout: pullTimeoutMs });

  await page.goto("/all");
  await page.getByRole("main").getByRole("heading", {
    name: fullContentFeed.titlePattern,
  }).click();
  const drawer = page.getByRole("dialog", { name: "Full content item" });
  await expect(drawer.getByText(fullContentArticleText)).toBeVisible();
  await expect(drawer.getByText("Short feed excerpt.")).toHaveCount(0);
  await drawer.getByRole("button", { name: "Cancel" }).click();

  // A fresh page load proves the option came back from the server.
  await page.goto("/feeds");
  await page.getByRole("main").getByRole("button", { name: "Edit Feed" }).click();
  const edit = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(edit).toBeVisible();
  await expect(
    edit.getByRole("switch", { name: "Fetch Full Content" }),
  ).toBeChecked();
});
