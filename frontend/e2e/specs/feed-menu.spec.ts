import { expect, test } from "../fixtures/app";

// The feed actions moved to Base UI during the Radix migration and lost their
// click handlers and Select labels along the way (d3b6aa6, b593d64), so these
// specs drive every step through the real buttons instead of opening dialogs
// through the store or the API. Moving a feed between groups is covered by
// groups.spec.ts.

test("renames a feed through the feed edit dialog", async ({
  page,
  api,
  feedServer,
}) => {
  const group = await api.createGroup("Reading");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "Fixture Feed",
    link: feedServer.url("/rss.xml"),
  });
  // Counts come from the cached feed list, so the initial pull must land before
  // the edit replaces that entry with the PATCH response.
  await expect
    .poll(async () => (await api.listItems(feed.id)).length, { timeout: 15_000 })
    .toBe(4);

  await page.goto("/feeds");
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  const feedRow = sidebar
    .getByRole("button", { name: "Fixture Feed" })
    .locator("xpath=..");
  // The per-feed badge is group-hover:hidden, so assert it before any step
  // that moves the mouse over the row.
  await expect(feedRow.getByText("4", { exact: true })).toBeVisible();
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
  const renamedRow = sidebar
    .getByRole("button", { name: "Renamed Feed" })
    .locator("xpath=..");
  await expect(renamedRow).toBeVisible();
  await expect(renamedRow.getByText("4", { exact: true })).toBeVisible();
});

test("deletes a feed and its articles after confirming", async ({
  page,
  api,
  feedServer,
}) => {
  const group = await api.createGroup("Reading");
  const feed = await api.createFeed({
    groupId: group.id,
    name: "Fixture Feed",
    link: feedServer.url("/rss.xml"),
  });
  // The initial pull runs in the background, so wait for its articles before
  // asserting that deletion removes them again.
  await expect
    .poll(async () => (await api.listItems(feed.id)).length, { timeout: 15_000 })
    .toBe(4);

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
    page.getByRole("complementary").getByRole("button", { name: "Fixture Feed" }),
  ).toBeHidden();

  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(
    main.getByText("No feeds yet. Go to Feed Management to add your first feed."),
  ).toBeVisible();
  await expect(main.getByText("RSS item one")).toBeHidden();
});
