import { defineConfig, devices } from "@playwright/test";

// Runs against the built `fusion` binary (see fixtures/app.ts), so the embedded
// frontend, auth cookies, and API behave exactly as they do in production.
export default defineConfig({
  testDir: "./specs",
  outputDir: "../test-results",
  // A test can wait up to 20s for fusion to become ready and another 20s for a
  // seeded pull, so Playwright's 30s default would turn a slow CI worker into a
  // generic timeout instead of the assertion that actually failed. The refresh
  // specs stack several more pull waits on top, hence the extra headroom.
  timeout: 90_000,
  fullyParallel: true,
  // Playwright defaults to half the cores; tests mostly wait on fusion and the
  // browser, so CI runners finish sooner with one worker per core.
  workers: process.env.CI ? "100%" : undefined,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: [
    ["list"],
    ["html", { outputFolder: "../playwright-report", open: "never" }],
  ],
  use: {
    // The frontend picks its locale from navigator.language; en-US resolves to
    // the "en" dictionary that specs assert against.
    locale: "en-US",
    timezoneId: "UTC",
    trace: "retain-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
