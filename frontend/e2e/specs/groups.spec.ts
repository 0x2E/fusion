import { expect, test } from "../fixtures/app";
import { atomFeed, rssFeed } from "../fixtures/feeds";

test("creates a group, moves a feed into it, and scopes the group view to its feeds", async ({
  page,
  seedFeed,
}) => {
  const reading = await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });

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
  await expect(
    main.getByRole("button", { name: "Toggle group Favorites 0", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Favorites", exact: true }),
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
    main.getByRole("button", { name: "Toggle group Favorites 1", exact: true }),
  ).toBeVisible();
  await expect(
    main.getByRole("button", { name: "Toggle group Reading 0", exact: true }),
  ).toBeVisible();

  // A second feed in the original group must stay out of the new group's view.
  await seedFeed({
    fixture: atomFeed,
    name: "Atom Fixture",
    group: reading.group,
  });

  await page
    .getByRole("button", { name: `Favorites ${rssFeed.itemCount}`, exact: true })
    .click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Favorites" }),
  ).toBeVisible();
  await expect(page).toHaveURL(/\/groups\/\d+\/unread$/);
  await expect(
    page.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(rssFeed.itemCount);
  await expect(
    page.getByRole("heading", { name: atomFeed.titlePattern }),
  ).toHaveCount(0);

  // The feed's original group shows only its own feed's articles. The Atom
  // feed was seeded through the API, so whether the sidebar already counts its
  // unread items depends on refetch timing; the group name alone identifies it.
  await page
    .getByRole("button", { name: /^Reading(?: \d+)?$/ })
    .click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Reading" }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: atomFeed.titlePattern }),
  ).toHaveCount(atomFeed.itemCount);
  await expect(
    page.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(0);
});
