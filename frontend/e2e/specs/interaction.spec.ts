import { expect, test } from "../fixtures/app";

// Whether a Base UI dialog really keeps global shortcuts from reaching the
// page behind it is a browser-level focus and key-event question, so it is
// checked here; the shortcut matching itself lives in vitest.
test("blocks global shortcuts behind an open dialog and resumes them after it closes", async ({
  page,
}) => {
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add Feed" }).click();

  const dialog = page.getByRole("dialog", { name: "Add Feed" });
  await expect(dialog).toBeVisible();

  await page.keyboard.press("Control+k");
  await expect(page.getByRole("dialog", { name: "Search" })).toHaveCount(0);

  await page.keyboard.press("g");
  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/feeds$/);
  await expect(dialog).toBeVisible();

  // The dialog still handles Escape, and shortcuts work again once it closes.
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await page.keyboard.press("Control+k");
  const search = page.getByRole("dialog", { name: "Search" });
  await expect(search).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(search).toBeHidden();
  await page.keyboard.press("g");
  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/unread$/);
});
