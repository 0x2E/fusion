import { expect, pullTimeoutMs, test } from "../fixtures/app";
import { rssFeed } from "../fixtures/feeds";

// The reader layout is chosen inside the reader and synced like the other
// preferences, so a centered reader must fill the viewport and survive a
// reload rather than only living in this tab's local state.
test("switches the reader to a centered layout and keeps it after a reload", async ({
  page,
  api,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/unread");
  await page.getByRole("heading", { name: "RSS item one" }).click();

  const drawer = page.getByRole("dialog", { name: "RSS item one" });
  const viewportWidth = await page.evaluate(
    () => document.documentElement.clientWidth,
  );

  const toggle = drawer.getByRole("button", { name: "Centered reader" });
  await toggle.hover();
  await expect(
    page.getByText("Centered reader", { exact: true }),
  ).toBeVisible();
  await toggle.click();
  // The toggle stays mounted across the switch, so focus is not lost.
  await expect(
    drawer.getByRole("button", { name: "Side reader" }),
  ).toBeFocused();
  await expect
    .poll(async () => (await drawer.boundingBox())?.width)
    .toBe(viewportWidth);

  // Wait for the preference to reach the server; otherwise the reload below
  // would only prove the local cache survived.
  await expect
    .poll(
      async () => {
        const response = await api.request.get("/api/settings");
        const body = (await response.json()) as {
          data: { reader_layout: string | null };
        };
        return body.data.reader_layout;
      },
      { timeout: pullTimeoutMs },
    )
    .toBe("center");

  await page.reload();
  await expect(
    drawer.getByRole("button", { name: "Side reader" }),
  ).toBeVisible();
  await expect
    .poll(async () => (await drawer.boundingBox())?.width)
    .toBe(viewportWidth);

  // Switching back restores the capped side drawer.
  await drawer.getByRole("button", { name: "Side reader" }).click();
  await expect(
    drawer.getByRole("button", { name: "Centered reader" }),
  ).toBeVisible();
  await expect
    .poll(async () => (await drawer.boundingBox())?.width)
    .toBeLessThan(viewportWidth);
});

// A phone has no room for the centered column, so the reader falls back to the
// full-width side drawer and hides the toggle without touching the stored
// choice: widening the window brings the centered layout back.
test("keeps the side reader on mobile and restores the centered one when wide", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rssFeed, name: "RSS Fixture" });
  await page.goto("/unread");
  await page.getByRole("heading", { name: "RSS item one" }).click();

  const drawer = page.getByRole("dialog", { name: "RSS item one" });
  await drawer.getByRole("button", { name: "Centered reader" }).click();
  await expect(
    drawer.getByRole("button", { name: "Side reader" }),
  ).toBeVisible();

  // Focus a control that survives both layouts, so the resize can prove it
  // does not pull keyboard focus out of the article.
  const sourceLink = drawer.getByRole("link", { name: "example.com" });
  await sourceLink.focus();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    drawer.getByRole("button", { name: "Centered reader" }),
  ).toHaveCount(0);
  await expect.poll(async () => (await drawer.boundingBox())?.width).toBe(390);

  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(
    drawer.getByRole("button", { name: "Side reader" }),
  ).toBeVisible();
  await expect(sourceLink).toBeFocused();
});
