import { defineConfig, devices } from "@playwright/test";

// Runs against the built `fusion` binary (see fixtures/app.ts), so the embedded
// frontend, auth cookies, and API behave exactly as they do in production.
export default defineConfig({
  testDir: "./specs",
  outputDir: "../test-results",
  fullyParallel: true,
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
