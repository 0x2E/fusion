import { expect, pullTimeoutMs, test } from "../fixtures/app";
import { orderedFeed, rssFeed } from "../fixtures/feeds";

const firstPageSize = 10;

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
    .poll(
      async () => {
        const response = await api.request.get("/api/settings");
        const body = (await response.json()) as {
          data: { mark_read_mode: string | null };
        };
        return body.data.mark_read_mode;
      },
      { timeout: pullTimeoutMs },
    )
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

test("fits the mark-read split button in the phone header", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.setViewportSize({ width: 390, height: 844 });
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
    expect(box!.x + box!.width).toBeLessThanOrEqual(390);
  }

  await menuButton.click();
  await expect(
    page.getByRole("menuitem", {
      name: `Mark loaded as read (${rssFeed.itemCount})`,
    }),
  ).toBeVisible();
});
