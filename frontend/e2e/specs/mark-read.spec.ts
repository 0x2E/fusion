import {
  expect,
  firstPageSize,
  phoneViewport,
  pullTimeoutMs,
  test,
} from "../fixtures/app";
import { atomFeed, orderedFeed, rssFeed } from "../fixtures/feeds";

test("marks unread articles beyond the loaded page after confirming", async ({
  page,
  api,
  seedFeed,
}) => {
  await seedFeed({ fixture: orderedFeed, name: "Ordered Fixture" });
  await page.goto("/unread");
  const main = page.getByRole("main");
  await expect(main.getByRole("heading", { level: 3 })).toHaveCount(
    firstPageSize,
  );

  await page.getByRole("button", { name: "Mark as read options" }).click();
  await expect(
    page.getByRole("menuitem", {
      name: `Mark loaded as read (${firstPageSize})`,
    }),
  ).toBeVisible();
  await page
    .getByRole("menuitem", {
      name: `Mark all as read (${orderedFeed.itemCount})`,
    })
    .click();

  const confirm = page.getByRole("dialog", { name: "Mark all as read?" });
  await expect(confirm).toBeVisible();
  await expect(confirm).toContainText(
    `Mark ${orderedFeed.itemCount} unread articles as read in All Articles?`,
  );
  await confirm
    .getByRole("button", { name: "Mark all as read", exact: true })
    .click();
  await expect(confirm).toBeHidden();

  // Loaded rows stay pinned and grayed in the unread view for undo.
  await expect(main.getByRole("heading", { level: 3 })).toHaveCount(
    firstPageSize,
  );
  await expect(
    page.getByRole("button", { name: "Unread 0", exact: true }),
  ).toBeVisible();

  // The chosen mode is saved on the server for this and other devices.
  await expect
    .poll(async () => (await api.getSettings()).mark_read_mode, {
      timeout: pullTimeoutMs,
    })
    .toBe("all");

  // Reload commits the pinned rows and shows that the unloaded eleventh item
  // was marked too, with the persisted mode on the main button.
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Unread 0", exact: true }),
  ).toBeVisible();
  await expect(main.getByText("No articles found")).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Mark all as read", exact: true }),
  ).toBeVisible();
});

test("marks all read directly when every unread article is loaded", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/unread");

  await page.getByRole("button", { name: "Mark as read options" }).click();
  await page
    .getByRole("menuitem", {
      name: `Mark all as read (${rssFeed.itemCount})`,
    })
    .click();

  await expect(page.getByRole("dialog")).toHaveCount(0);
  const main = page.getByRole("main");
  await expect(main.getByRole("heading", { level: 3 })).toHaveCount(
    rssFeed.itemCount,
  );
  await expect(
    page.getByRole("button", { name: "Unread 0", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Mark all as read", exact: true }),
  ).toBeVisible();
});

test("marks all read within one feed and leaves other feeds unread, also after a reload", async ({
  page,
  api,
  seedFeed,
}) => {
  const rss = await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  const atom = await seedFeed({
    fixture: atomFeed,
    name: "Atom Fixture",
    group: rss.group,
  });
  await page.goto(`/feeds/${rss.feed.id}/unread`);
  const main = page.getByRole("main");
  const sidebar = page.getByRole("complementary");
  await expect(
    main.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(rssFeed.itemCount);

  await page.getByRole("button", { name: "Mark as read options" }).click();
  await page
    .getByRole("menuitem", {
      name: `Mark all as read (${rssFeed.itemCount})`,
    })
    .click();

  // The scoped feed has nothing unread (its row carries no count); the other
  // feed keeps its full unread count.
  const rssRow = sidebar.getByRole("button", {
    name: "RSS Fixture",
    exact: true,
  });
  const atomRow = sidebar.getByRole("button", {
    name: `Atom Fixture ${atomFeed.itemCount}`,
    exact: true,
  });
  await expect(rssRow).toBeVisible();
  await expect(atomRow).toBeVisible();
  // The rows update optimistically, so wait for the server to store the read
  // state before reloading; a reload cancels an in-flight request.
  await expect
    .poll(
      async () =>
        (await api.listFeeds()).find((f) => f.id === rss.feed.id)
          ?.unread_count,
      { timeout: pullTimeoutMs },
    )
    .toBe(0);

  // Reload shows the stored state: the scoped feed has no unread articles and
  // the other feed's articles were never touched.
  await page.reload();
  await expect(rssRow).toBeVisible();
  await expect(atomRow).toBeVisible();
  await expect(main.getByText("No articles found")).toBeVisible();

  await atomRow.click();
  await expect(page).toHaveURL(new RegExp(`/feeds/${atom.feed.id}/unread$`));
  await expect(
    main.getByRole("heading", { name: atomFeed.titlePattern }),
  ).toHaveCount(atomFeed.itemCount);
});

test("fits the mark-read split button in the phone header", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.setViewportSize(phoneViewport);
  await page.goto("/unread");

  const mainButton = page.getByRole("button", {
    name: "Mark loaded as read",
    exact: true,
  });
  const menuButton = page.getByRole("button", {
    name: "Mark as read options",
    exact: true,
  });
  await expect(mainButton).toBeVisible();
  await expect(menuButton).toBeVisible();

  for (const control of [mainButton, menuButton]) {
    const box = await control.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(phoneViewport.width);
  }

  await menuButton.click();
  await expect(
    page.getByRole("menuitem", {
      name: `Mark loaded as read (${rssFeed.itemCount})`,
    }),
  ).toBeVisible();
});
