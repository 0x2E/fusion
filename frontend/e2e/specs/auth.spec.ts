import { expect, test, type Page } from "../fixtures/app";

// The fixtures sign in through the API for speed; the login UI specs must start
// without a session so the login form and redirects are actually exercised.
test.describe("without a session", () => {
  test.use({ storageState: { cookies: [], origins: [] } });

  test("redirects unauthenticated visitors to the login page", async ({
    page,
  }) => {
    await page.goto("/");

    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByLabel("Password")).toBeVisible();
  });

  test("shows an error for a wrong password", async ({ page }) => {
    await page.goto("/login");
    await page.getByLabel("Password").fill("wrong-password");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(page.getByText("Invalid password")).toBeVisible();
    await expect(page).toHaveURL(/\/login$/);
  });

  test("signs in with the configured password", async ({ page, app }) => {
    await signIn(page, app.password);

    await expect(
      page.getByRole("heading", { name: "All Articles" }),
    ).toBeVisible();
  });
});

// Starts from the API-seeded session; signing out must end it on the server,
// not just on this page.
test("signs out back to the login page and ends the session", async ({
  page,
}) => {
  await page.goto("/unread");

  page.once("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Sign out" }).click();

  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByLabel("Password")).toBeVisible();

  await page.goto("/unread");
  await expect(page).toHaveURL(/\/login$/);
});

async function signIn(page: Page, password: string): Promise<void> {
  await page.goto("/login");
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page).toHaveURL(/\/unread$/);
}
