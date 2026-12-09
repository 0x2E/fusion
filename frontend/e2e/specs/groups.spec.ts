import { expect, test } from "../fixtures/app";

const seedTimeoutMs = 20_000;

test("creates a group, moves a feed into it, and scopes the group view to its feeds", async ({
  page,
  api,
  feedServer,
}) => {
  const reading = await api.createGroup("Reading");
  const rss = await api.createFeed({
    groupId: reading.id,
    name: "RSS Fixture",
    link: feedServer.url("/rss.xml"),
  });
  await expect
    .poll(() => api.listItems(rss.id), { timeout: seedTimeoutMs })
    .toHaveLength(4);

  // Create the target group through the UI.
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Group" }).click();
  const groupDialog = page.getByRole("dialog", { name: "Add Group" });
  await expect(groupDialog).toBeVisible();
  await groupDialog.getByLabel("Group name").fill("Favorites");
  await groupDialog.getByRole("button", { name: "Create" }).click();
  await expect(groupDialog).toBeHidden();
  await expect(
    page.getByRole("button", { name: "Toggle group Favorites" }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: /^Favorites/ }),
  ).toBeVisible();

  // Move the only feed into the new group through the feed edit dialog.
  await page.getByRole("button", { name: "Edit Feed" }).click();
  const editDialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(editDialog).toBeVisible();
  await editDialog.getByRole("combobox", { name: "Group" }).click();
  await page.getByRole("option", { name: "Favorites" }).click();
  await editDialog.getByRole("button", { name: "Save" }).click();
  await expect(editDialog).toBeHidden();

  // The management page now holds the feed under the new group.
  await expect(
    page.getByRole("button", { name: "Toggle group Favorites" }),
  ).toContainText("1");
  await expect(
    page.getByRole("button", { name: "Toggle group Reading" }),
  ).toContainText("0");

  // A second feed in the original group must stay out of the new group's view.
  const atom = await api.createFeed({
    groupId: reading.id,
    name: "Atom Fixture",
    link: feedServer.url("/atom.xml"),
  });
  await expect
    .poll(() => api.listItems(atom.id), { timeout: seedTimeoutMs })
    .toHaveLength(3);

  await page.getByRole("button", { name: /^Favorites/ }).click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Favorites" }),
  ).toBeVisible();
  await expect(page).toHaveURL(/\/groups\/\d+\/unread$/);
  await expect(page.getByRole("heading", { name: /^RSS item/ })).toHaveCount(4);
  await expect(page.getByRole("heading", { name: /^Atom item/ })).toHaveCount(
    0,
  );

  // The feed's original group shows only its own feed's articles.
  await page.getByRole("button", { name: /^Reading/ }).click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Reading" }),
  ).toBeVisible();
  await expect(page.getByRole("heading", { name: /^Atom item/ })).toHaveCount(3);
  await expect(page.getByRole("heading", { name: /^RSS item/ })).toHaveCount(0);
});
