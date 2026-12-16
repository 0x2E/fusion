import { expect, pullTimeoutMs, test } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

test("subscribes to a feed through the add feed dialog", async ({
  page,
  api,
  feedServer,
}) => {
  const feedName = "Local RSS";
  const feedURL = feedServer.url(rssFeed.path);

  await page.goto("/feeds");
  await expect(
    page.getByRole("heading", { name: "Manage Feeds" }),
  ).toBeVisible();

  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(feedURL);
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Add Feed" }).click();

  // The dialog only closes after the create request succeeds.
  await expect(dialog).toBeHidden();

  // No polling: a successful create response means the feed is already listed.
  const feed = (await api.listFeeds()).find(
    (candidate) => candidate.name === feedName,
  );
  if (!feed) {
    throw new Error(`feed ${feedName} was not created`);
  }
  await expect
    .poll(() => api.listItems(feed.id), { timeout: pullTimeoutMs })
    .toHaveLength(rssFeed.itemCount);

  // The new subscription shows up in the sidebar and lists its articles.
  const sidebarFeed = page.getByRole("button", {
    name: `${feedName} ${rssFeed.itemCount}`,
    exact: true,
  });
  await expect(sidebarFeed).toBeVisible();
  await sidebarFeed.click();

  await expect(page).toHaveURL(new RegExp(`/feeds/${feed.id}/unread$`));
  await expect(
    page.getByRole("heading", { level: 2, name: feedName }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(rssFeed.itemCount);
});

test("updates the new feed's counts once its first pull finishes", async ({
  page,
  feedServer,
}) => {
  const feedName = "Slow RSS";
  const held = feedServer.hold(rssFeed.path);

  await page.goto("/feeds");
  await expect(
    page.getByRole("heading", { name: "Manage Feeds" }),
  ).toBeVisible();

  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(
    feedServer.url(rssFeed.path),
  );
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Add Feed" }).click();

  // Submitting validates the URL first, so discovery reaches the held origin
  // before the create request: the page sniff fetches the feed and the root
  // well-known fallback probes the same path again. Let both through so the
  // dialog can close; the initial pull, which the create request starts, parks
  // next and stays held.
  await held.waitForRequest();
  held.releaseNext();
  await held.waitForRequest();
  held.releaseNext();
  await expect(dialog).toBeHidden();

  const main = page.getByRole("main");
  await expect(main.getByText(feedName)).toBeVisible();
  await held.waitForRequest();

  // The feed is listed before its first pull; its counts must move on their
  // own when the pull lands, without a reload or another mutation.
  await expect(main.getByText("0 articles")).toBeVisible();
  held.release();
  await expect(
    main.getByText(`${rssFeed.itemCount} articles`),
  ).toBeVisible({ timeout: pullTimeoutMs });

  // Opening the feed after the observed pull shows its articles.
  await page
    .getByRole("complementary")
    .getByRole("button", {
      name: `${feedName} ${rssFeed.itemCount}`,
      exact: true,
    })
    .click();
  await expect(
    page.getByRole("heading", { name: rssFeed.titlePattern }),
  ).toHaveCount(rssFeed.itemCount);
});

test("creates a feed with advanced refresh and proxy fields", async ({
  page,
  api,
  feedServer,
}) => {
  const feedName = "Advanced RSS";
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await dialog.getByRole("textbox", { name: "Feed URL" }).fill(
    feedServer.url(rssFeed.path),
  );
  await dialog.getByRole("textbox", { name: "Feed Name" }).fill(feedName);
  await dialog.getByRole("button", { name: "Advanced Settings" }).click();
  await dialog.getByRole("combobox", { name: "Refresh Frequency" }).click();
  await page.getByRole("option", { name: "1h" }).click();

  const proxy = dialog.getByRole("textbox", { name: "HTTP Proxy" });
  await proxy.fill("http://127.0.0.1:1");
  await expect(proxy).toHaveValue("http://127.0.0.1:1");
  await proxy.fill("");

  await dialog.getByRole("button", { name: "Add Feed" }).click();
  await expect(dialog).toBeHidden();

  await expect
    .poll(async () => {
      const feed = (await api.listFeeds()).find(
        (candidate) => candidate.name === feedName,
      );
      return {
        refresh: feed?.refresh_interval_seconds ?? null,
        proxy: feed?.proxy ?? null,
      };
    })
    .toEqual({ refresh: 3600, proxy: null });
});
