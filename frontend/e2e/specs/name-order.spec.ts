import { expect, test } from "../fixtures/app";
import { atomFeed, rssFeed } from "../fixtures/feeds";

// Groups and feeds share one name order: case-insensitive, numeric-aware, and
// with the default group sorted by its name instead of pinned first.

test("lists groups and feeds by name in the sidebar and feed management", async ({
  page,
  api,
  seedFeed,
}) => {
  // Names a case-sensitive or creation-ordered list would get wrong: digit
  // runs compare by value, "alpha" sorts before "Default", and the default
  // group lands in the middle instead of first.
  await api.createGroup("Zulu");
  await api.createGroup("2 Two");
  await api.createGroup("10 Ten");
  const alpha = await api.createGroup("alpha");
  await seedFeed({ fixture: atomFeed, name: "2 News", group: alpha });
  await seedFeed({ fixture: rssFeed, name: "10 News", group: alpha });

  await page.goto("/all");
  const sidebar = page.getByRole("complementary");
  await expect(
    sidebar.getByRole("button", { name: /^(2 Two|10 Ten|alpha|Default|Zulu)/ }),
  ).toHaveText([/^2 Two/, /^10 Ten/, /^alpha/, /^Default/, /^Zulu/]);
  await expect(
    sidebar.getByRole("button", { name: /^(2 News|10 News)/ }),
  ).toHaveText([/^2 News$/, /^10 News$/]);

  // Feed management renders the same order, not the order they were created in.
  await page.getByRole("button", { name: "Manage Feeds" }).click();
  const main = page.getByRole("main");
  await expect(
    main.getByRole("button", { name: /^Toggle group / }),
  ).toHaveText([/^2 Two/, /^10 Ten/, /^alpha/, /^Default/, /^Zulu/]);
  await expect(main.getByText(/^(2 News|10 News)$/)).toHaveText([
    "2 News",
    "10 News",
  ]);
});
