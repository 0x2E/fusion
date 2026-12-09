import { expect, test } from "../fixtures/app";
import { atomFeed, rssFeed } from "../fixtures/feeds";

// Batch move from feed management: several feeds selected (one by hand, one by
// its group) land in the target group together, the sidebar shows them there
// in name order, and selection mode ends.

test("moves feeds selected one by one and by group into another group", async ({
  page,
  api,
  seedFeed,
}) => {
  await seedFeed({
    fixture: atomFeed,
    name: "Atom Fixture",
    groupName: "Atom",
  });
  await seedFeed({
    fixture: rssFeed,
    name: "RSS Fixture",
    groupName: "Reading",
  });
  await api.createGroup("Favorites");

  await page.goto("/feeds");
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");

  await main.getByRole("button", { name: "Select", exact: true }).click();
  await main
    .getByRole("checkbox", { name: "Select all feeds in Atom" })
    .click();
  await main
    .getByRole("checkbox", { name: "RSS Fixture", exact: true })
    .click();
  await expect(main.getByText("2 selected")).toBeVisible();

  await main.getByRole("combobox", { name: "Move to group" }).click();
  await page.getByRole("option", { name: "Favorites" }).click();
  await main.getByRole("button", { name: "Move", exact: true }).click();

  // The move ends selection mode instead of leaving the user in it.
  await expect(
    main.getByRole("button", { name: "Select", exact: true }),
  ).toHaveAttribute("aria-pressed", "false");
  await expect(main.getByRole("checkbox")).toHaveCount(0);
  await expect(
    main.getByRole("combobox", { name: "Move to group" }),
  ).toHaveCount(0);

  // The sidebar holds both feeds under the target group, sorted by name, and
  // the groups they left are empty.
  await expect(
    sidebar.getByRole("button", {
      name: /^(Atom|Default|Favorites|Reading|Atom Fixture|RSS Fixture)/,
    }),
  ).toHaveText([
    /^Atom$/,
    /^Default$/,
    /^Favorites/,
    /^Atom Fixture$/,
    /^RSS Fixture$/,
    /^Reading$/,
  ]);
});
