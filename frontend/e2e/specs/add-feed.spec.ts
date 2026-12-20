import { expect, pullTimeoutMs, test, type Page } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

async function openAddFeedDialog(page: Page) {
  await page.goto("/feeds");
  await expect(
    page.getByRole("heading", { name: "Manage Feeds" }),
  ).toBeVisible();

  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();
  return dialog;
}

test("subscribes to a feed and updates its counts once the first pull finishes", async ({
  page,
  api,
  feedServer,
}) => {
  const feedName = "Local RSS";
  const held = feedServer.hold(rssFeed.path);

  // Submitting validates the URL first, so discovery probes the held origin
  // before the create request is sent. How many probes feedfinder makes is not
  // this spec's concern: pass whatever is waiting until the create request is
  // issued, then release stragglers once more. The initial pull only starts
  // after the create request reaches the backend, so it is the first request
  // that parks afterwards.
  let createIssued = false;
  await page.route("**/api/feeds", async (route) => {
    if (route.request().method() === "POST") {
      createIssued = true;
      held.releaseWaiting();
    }
    await route.continue();
  });

  const dialog = await openAddFeedDialog(page);
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(
    feedServer.url(rssFeed.path),
  );
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Add Feed" }).click();

  await expect
    .poll(
      () => {
        // Once the create request is out the next request is the initial pull,
        // which must stay parked.
        if (!createIssued) {
          held.releaseWaiting();
        }
        return createIssued;
      },
      { timeout: pullTimeoutMs },
    )
    .toBe(true);
  // The dialog only closes after the create request succeeds.
  await expect(dialog).toBeHidden();
  await held.waitForRequest();

  // The feed is listed before its first pull; its counts must move on their
  // own when the pull lands, without a reload or another mutation.
  const main = page.getByRole("main");
  await expect(main.getByText(feedName)).toBeVisible();
  await expect(main.getByText("0 articles")).toBeVisible();
  held.release();
  await expect(main.getByText(`${rssFeed.itemCount} articles`)).toBeVisible({
    timeout: pullTimeoutMs,
  });

  // Opening the subscription from the sidebar lists its articles.
  const feed = (await api.listFeeds()).find(
    (candidate) => candidate.name === feedName,
  );
  if (!feed) {
    throw new Error(`feed ${feedName} was not created`);
  }
  await page
    .getByRole("complementary")
    .getByRole("button", {
      name: `${feedName} ${rssFeed.itemCount}`,
      exact: true,
    })
    .click();
  await expect(page).toHaveURL(new RegExp(`/feeds/${feed.id}/unread$`));
  await expect(
    main.getByRole("heading", { level: 2, name: feedName }),
  ).toBeVisible();
  await expect(
    main.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(rssFeed.itemCount);
});

test("creates a feed with a custom refresh interval that the edit dialog shows after a reload", async ({
  page,
  feedServer,
}) => {
  const feedName = "Hourly RSS";
  const dialog = await openAddFeedDialog(page);
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(
    feedServer.url(rssFeed.path),
  );
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Advanced Settings" }).click();
  await dialog.getByRole("combobox", { name: "Refresh Frequency" }).click();
  await page.getByRole("option", { name: "1h" }).click();
  await dialog.getByRole("button", { name: "Add Feed" }).click();
  await expect(dialog).toBeHidden();

  // A fresh page load proves the interval came back from the server instead of
  // lingering in the client's cache.
  await page.reload();
  const main = page.getByRole("main");
  await expect(main.getByText(feedName)).toBeVisible();
  await main.getByRole("button", { name: "Edit Feed" }).click();

  const edit = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(edit).toBeVisible();
  // A non-default interval opens the advanced section by itself.
  await expect(
    edit.getByRole("combobox", { name: "Refresh Frequency" }),
  ).toContainText("1h");
});
