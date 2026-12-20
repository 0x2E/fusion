import { expect, test } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

// Protects the feed row actions on the Manage Feeds page: renaming keeps the
// cached article count on the sidebar row, and unsubscribing removes both the
// feed row and its articles. Moving a feed between groups lives in
// groups.spec.ts.

test("renames a feed through the feed edit dialog", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "Fixture Feed" });

  await page.goto("/feeds");
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  await expect(
    sidebar.getByRole("button", {
      name: `Fixture Feed ${rssFeed.itemCount}`,
      exact: true,
    }),
  ).toBeVisible();
  await expect(main.getByText("Fixture Feed")).toBeVisible();

  await main.getByRole("button", { name: "Edit Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(dialog).toBeVisible();
  // Base UI's Select.Value renders the raw value unless items carry labels.
  await expect(dialog.getByRole("combobox", { name: "Group" })).toContainText(
    "Reading",
  );

  await dialog.getByRole("textbox", { name: "Feed Name" }).fill("Renamed Feed");
  await dialog.getByRole("button", { name: "Save" }).click();

  await expect(dialog).toBeHidden();
  await expect(main.getByText("Renamed Feed")).toBeVisible();
  await expect(main.getByText("Fixture Feed")).toBeHidden();
  await expect(
    sidebar.getByRole("button", {
      name: `Renamed Feed ${rssFeed.itemCount}`,
      exact: true,
    }),
  ).toBeVisible();

  // The name is stored, not just cached: it survives a reload.
  await page.reload();
  await expect(main.getByText("Renamed Feed")).toBeVisible();
  await expect(main.getByText("Fixture Feed")).toBeHidden();
  await expect(
    sidebar.getByRole("button", {
      name: `Renamed Feed ${rssFeed.itemCount}`,
      exact: true,
    }),
  ).toBeVisible();
});

test("deletes a feed and its articles after confirming", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "Fixture Feed" });

  await page.goto("/all");
  await expect(page.getByRole("main").getByText("RSS item one")).toBeVisible();

  await page.getByRole("button", { name: "Manage Feeds" }).click();
  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Edit Feed" }).click();

  const editDialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(editDialog).toBeVisible();
  await editDialog.getByRole("button", { name: "Unsubscribe" }).click();

  const confirmDialog = page.getByRole("dialog", { name: "Unsubscribe Feed" });
  await expect(confirmDialog).toBeVisible();
  await expect(
    confirmDialog.getByText(/unsubscribe from "Fixture Feed"\?/),
  ).toBeVisible();
  await confirmDialog.getByRole("button", { name: "Unsubscribe" }).click();

  await expect(confirmDialog).toBeHidden();
  await expect(editDialog).toBeHidden();
  await expect(
    main.getByText("No feeds yet. Use Add above to create your first feed."),
  ).toBeVisible();
  await expect(
    page
      .getByRole("complementary")
      .getByRole("button", { name: /^Fixture Feed/ }),
  ).toHaveCount(0);

  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(
    main.getByText("No feeds yet. Go to Feed Management to add your first feed."),
  ).toBeVisible();
  await expect(main.getByText("RSS item one")).toBeHidden();
});

test("updates a feed's advanced refresh and proxy fields and shows them after a reload", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "Fixture Feed" });

  await page.goto("/feeds");
  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Edit Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Advanced Settings" }).click();
  await dialog.getByRole("combobox", { name: "Refresh Frequency" }).click();
  await page.getByRole("option", { name: "1h" }).click();

  const proxy = dialog.getByRole("textbox", { name: "HTTP Proxy" });
  await proxy.fill("http://127.0.0.1:1");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();

  // A fresh page load proves the saved values hydrate the dialog from the
  // server instead of lingering in the client's cache.
  await page.reload();
  await main.getByRole("button", { name: "Edit Feed" }).click();
  const reopened = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(reopened).toBeVisible();
  // Saved advanced values open the section by themselves.
  await expect(
    reopened.getByRole("combobox", { name: "Refresh Frequency" }),
  ).toContainText("1h");
  await expect(
    reopened.getByRole("textbox", { name: "HTTP Proxy" }),
  ).toHaveValue("http://127.0.0.1:1");
});
