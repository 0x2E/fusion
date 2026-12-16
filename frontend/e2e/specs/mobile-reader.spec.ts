import { expect, test } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

const phoneViewport = { width: 390, height: 844 };

// The reader actions are thumb-reach controls on a phone, so they belong to
// the floating bar at the bottom and the header must not render a second copy.
test("puts the reader controls at the bottom of a phone screen", async ({
  api,
  page,
  seedFeed,
}) => {
  // New installs mark an article read on open; this spec drives read state by hand.
  await api.setAutoMarkRead("off");
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.setViewportSize(phoneViewport);
  await page.goto("/unread");
  await page.getByRole("heading", { name: "RSS item four" }).click();

  const drawer = page.getByRole("dialog", { name: "RSS item four" });
  const controls = [
    drawer.getByRole("button", { name: "Previous", exact: true }),
    drawer.getByRole("button", { name: "Mark as read", exact: true }),
    drawer.getByRole("button", { name: "Star", exact: true }),
    drawer.getByRole("link", { name: "Original", exact: true }),
    drawer.getByRole("button", { name: "Next", exact: true }),
  ];

  for (const control of controls) {
    await expect(control).toHaveCount(1);
    await expect(control).toBeVisible();
    expect((await control.boundingBox())?.y).toBeGreaterThan(
      phoneViewport.height / 2,
    );
  }

  // Without the header the close button floats over the article, so the
  // title must start below it instead of running underneath.
  const closeBox = await drawer
    .getByRole("button", { name: "Cancel", exact: true })
    .boundingBox();
  const titleBox = await drawer
    .getByRole("heading", { level: 1, name: "RSS item four" })
    .boundingBox();
  expect(titleBox?.y).toBeGreaterThanOrEqual(
    (closeBox?.y ?? Infinity) + (closeBox?.height ?? 0),
  );
});

test("marks, stars and pages through articles from the phone bottom bar", async ({
  api,
  page,
  seedFeed,
}) => {
  // New installs mark an article read on open; this spec drives read state by hand.
  await api.setAutoMarkRead("off");
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.setViewportSize(phoneViewport);
  await page.goto("/unread");
  await page.getByRole("heading", { name: "RSS item two" }).click();

  const drawer = page.getByRole("dialog", { name: "RSS item two" });
  await drawer
    .getByRole("button", { name: "Mark as read", exact: true })
    .click();
  await expect(
    drawer.getByRole("button", { name: "Mark as unread", exact: true }),
  ).toBeVisible();

  await drawer.getByRole("button", { name: "Star", exact: true }).click();
  await expect(
    drawer.getByRole("button", { name: "Unstar", exact: true }),
  ).toBeVisible();

  // Newest first, so the next article in the list is the older item one.
  await drawer.getByRole("button", { name: "Next", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "RSS item one" })).toBeVisible();
});
