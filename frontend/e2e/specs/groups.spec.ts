import { expect, test } from "../fixtures/app";
import { atomFeed, rssFeed } from "../fixtures/feeds";

test("creates a group, moves a feed into it, and scopes the group view to its feeds", async ({
  page,
  seedFeed,
}) => {
  // Names sort the feed that moves first, so its "Edit Feed" button is the first.
  const reading = await seedFeed({ fixture: rssFeed, name: "Alpha RSS" });
  await seedFeed({
    fixture: atomFeed,
    name: "Beta Atom",
    group: reading.group,
  });

  // Create the target group through the UI.
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Group" }).click();
  const groupDialog = page.getByRole("dialog", { name: "Add Group" });
  await expect(groupDialog).toBeVisible();
  await groupDialog.getByLabel("Group name").fill("Favorites");
  await groupDialog.getByRole("button", { name: "Create" }).click();
  await expect(groupDialog).toBeHidden();
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  await expect(
    main.getByRole("button", { name: "Toggle group Favorites 0", exact: true }),
  ).toBeVisible();
  await expect(
    sidebar.getByRole("button", { name: "Favorites", exact: true }),
  ).toBeVisible();

  // Move the first feed into the new group through the feed edit dialog.
  await main.getByRole("button", { name: "Edit Feed" }).first().click();
  const editDialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(editDialog).toBeVisible();
  await editDialog.getByRole("combobox", { name: "Group" }).click();
  await page.getByRole("option", { name: "Favorites" }).click();
  await editDialog.getByRole("button", { name: "Save" }).click();
  await expect(editDialog).toBeHidden();

  // The management page now holds the feed under the new group.
  await expect(
    main.getByRole("button", { name: "Toggle group Favorites 1", exact: true }),
  ).toBeVisible();
  await expect(
    main.getByRole("button", { name: "Toggle group Reading 1", exact: true }),
  ).toBeVisible();

  // The new group's view must stay free of the feed left in the old group.
  await sidebar
    .getByRole("button", { name: `Favorites ${rssFeed.itemCount}`, exact: true })
    .click();
  await expect(
    main.getByRole("heading", { level: 2, name: "Favorites" }),
  ).toBeVisible();
  await expect(page).toHaveURL(/\/groups\/\d+\/unread$/);
  await expect(
    main.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(rssFeed.itemCount);
  await expect(
    main.getByRole("heading", { name: atomFeed.titlePattern }),
  ).toHaveCount(0);

  // The feed's original group shows only its own feed's articles.
  await sidebar
    .getByRole("button", { name: `Reading ${atomFeed.itemCount}`, exact: true })
    .click();
  await expect(
    main.getByRole("heading", { level: 2, name: "Reading" }),
  ).toBeVisible();
  await expect(
    main.getByRole("heading", { name: atomFeed.titlePattern }),
  ).toHaveCount(atomFeed.itemCount);
  await expect(
    main.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(0);
});

test("renames a group, rejects a duplicate name, and keeps the new name after a reload", async ({
  page,
  seedFeed,
}) => {
  // Feed management only lists groups once a feed exists.
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });

  await page.goto("/feeds");
  const main = page.getByRole("main");
  // Groups list by name and "Reading" sorts after the default group, so its
  // rename button is the last one.
  const rename = main.getByRole("button", { name: "Rename group" }).last();

  // A name another group already uses is refused and the group keeps its name.
  await rename.click();
  await main.getByRole("textbox", { name: "Group name" }).fill("Default");
  await main.getByRole("textbox", { name: "Group name" }).press("Enter");
  await expect(
    page.getByText("A group with this name already exists"),
  ).toBeVisible();
  await expect(
    main.getByRole("button", { name: "Toggle group Reading 1", exact: true }),
  ).toBeVisible();

  await rename.click();
  await main.getByRole("textbox", { name: "Group name" }).fill("News");
  await main.getByRole("textbox", { name: "Group name" }).press("Enter");
  await expect(page.getByText("Group renamed")).toBeVisible();
  await expect(
    main.getByRole("button", { name: "Toggle group News 1", exact: true }),
  ).toBeVisible();

  await page.reload();
  await expect(
    main.getByRole("button", { name: "Toggle group News 1", exact: true }),
  ).toBeVisible();
  await expect(
    main.getByRole("button", { name: /^Toggle group Reading/ }),
  ).toHaveCount(0);
});

test("deletes a group and moves its feed back to the default group", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });

  await page.goto("/feeds");
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  await expect(
    main.getByRole("button", { name: "Toggle group Reading 1", exact: true }),
  ).toBeVisible();

  // The default group cannot be deleted, so this is the only delete button.
  await main.getByRole("button", { name: "Delete Group" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete Group" });
  await expect(dialog).toBeVisible();
  await expect(
    dialog.getByText("All feeds in this group (1) will be moved to Default."),
  ).toBeVisible();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect(dialog).toBeHidden();

  // The group is gone and its feed lives on under Default, before and after a
  // reload.
  for (const reload of [false, true]) {
    if (reload) {
      await page.reload();
    }
    await expect(
      main.getByRole("button", { name: /^Toggle group Reading/ }),
    ).toHaveCount(0);
    await expect(
      main.getByRole("button", { name: "Toggle group Default 1", exact: true }),
    ).toBeVisible();
    await expect(main.getByText("RSS Fixture")).toBeVisible();
    await expect(
      sidebar.getByRole("button", {
        name: `RSS Fixture ${rssFeed.itemCount}`,
        exact: true,
      }),
    ).toBeVisible();
  }
});
