import { spawn, type ChildProcess } from "node:child_process";
import { mkdtemp, rm } from "node:fs/promises";
import { createServer } from "node:net";
import os from "node:os";
import path from "node:path";
import { StringDecoder } from "node:string_decoder";
import { fileURLToPath } from "node:url";
import {
  expect,
  test as base,
  type APIRequestContext,
  type BrowserContextOptions,
} from "@playwright/test";
import type { Feed, Group, Item, Settings } from "../../src/lib/api/types";
import { startFeedServer, type FeedServer } from "./feed-server";
import type { FeedFixture } from "./feeds";

export { expect } from "@playwright/test";
export type { FeedServer } from "./feed-server";
export type { Page } from "@playwright/test";

/**
 * How long a background pull or seed may take. Kept in one place so specs do
 * not scatter their own wait limits.
 */
export const pullTimeoutMs = 20_000;

/** Viewport the phone-layout specs share; narrow enough to trigger the mobile UI. */
export const phoneViewport = { width: 390, height: 844 };

/** The default "Articles per load": the first page of a long list. */
export const firstPageSize = 10;

// Override with FUSION_E2E_BIN to run against a binary built elsewhere.
const defaultBinaryPath = fileURLToPath(
  new URL("../../../build/fusion", import.meta.url),
);
const testPassword = "fusion-e2e-password";
const readinessTimeoutMs = 20_000;
const shutdownTimeoutMs = 5_000;

type StorageState = Exclude<BrowserContextOptions["storageState"], undefined>;

export interface App {
  /** Origin of this test's fusion process, e.g. `http://127.0.0.1:41234`. */
  baseURL: string;
  password: string;
}

export interface CreateFeedInput {
  groupId: number;
  name: string;
  link: string;
  siteUrl?: string;
}

export interface SeedFeedOptions {
  /** Fixture the feed server serves as the feed's origin. */
  fixture: FeedFixture;
  /** Feed name shown in the UI. */
  name: string;
  /**
   * Existing group to seed into; a new group is created when omitted. Group
   * names are unique, so a second feed in the same test passes the first
   * seed's `group` (or a different `groupName`).
   */
  group?: Group;
  /** Name for the group created when `group` is omitted (default "Reading"). */
  groupName?: string;
}

export interface SeededFeed {
  group: Group;
  feed: Feed;
  fixture: FeedFixture;
}

// Thin wrapper over the authenticated request context. Keep helpers limited to
// what specs repeat; use `api.request` for anything else.
export interface Api {
  request: APIRequestContext;
  createGroup(name: string): Promise<Group>;
  createFeed(input: CreateFeedInput): Promise<Feed>;
  listFeeds(): Promise<Feed[]>;
  refreshFeed(feedId: number): Promise<void>;
  listItems(feedId: number): Promise<Item[]>;
  markItemsRead(ids: number[]): Promise<void>;
  getSettings(): Promise<Settings>;
  setAutoMarkRead(option: "off" | "open" | "5" | "10" | "30"): Promise<void>;
}

type Fixtures = {
  app: App;
  api: Api;
  baseURL: string;
  feedServer: FeedServer;
  pageErrors: void;
  seedFeed(options: SeedFeedOptions): Promise<SeededFeed>;
  storageState: StorageState;
};

// Tests import `test` from here instead of @playwright/test:
//
//   import { expect, test } from "../fixtures/app";
//
//   test("shows seeded items", async ({ page, seedFeed }) => {
//     await seedFeed({ fixture: rssFeed, name: "Fixture" });
//     await page.goto("/unread");
//   });
//
// Every test gets its own fusion process and database, and `page`/`api` start
// authenticated via the session cookie produced by the storageState override below.
export const test = base.extend<Fixtures>({
  app: async ({}, use, testInfo) => {
    const tempDir = await mkdtemp(path.join(os.tmpdir(), "fusion-e2e-"));
    const port = await getFreePort();
    const baseURL = `http://127.0.0.1:${port}`;
    const output = new ProcessOutput();
    const env = { ...process.env };
    for (const key of Object.keys(env)) {
      // Inherited FUSION_* settings (OIDC, rate limits, pull tuning) could
      // change behavior under the tests, so only the fixture's values apply.
      if (key.startsWith("FUSION_")) {
        delete env[key];
      }
    }

    const child = spawn(process.env.FUSION_E2E_BIN || defaultBinaryPath, [], {
      env: {
        ...env,
        FUSION_ALLOW_PRIVATE_FEEDS: "true",
        FUSION_DB_PATH: path.join(tempDir, "fusion.db"),
        FUSION_LOG_FORMAT: "text",
        FUSION_PASSWORD: testPassword,
        FUSION_PORT: String(port),
      },
      stdio: ["ignore", "pipe", "pipe"],
    });
    child.stdout?.on("data", (chunk: Buffer) => output.append(chunk));
    child.stderr?.on("data", (chunk: Buffer) => output.append(chunk));

    try {
      await waitForReady(baseURL, child, output);
      await use({ baseURL, password: testPassword });
    } finally {
      if (testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach("fusion.log", {
          body: output.read(),
          contentType: "text/plain",
        });
      }
      await stopProcess(child);
      await rm(tempDir, { recursive: true, force: true });
    }
  },

  baseURL: async ({ app }, use) => {
    await use(app.baseURL);
  },

  // Logging in through the API and feeding the cookie to the browser context
  // keeps specs independent of the login UI.
  storageState: async ({ app, playwright }, use) => {
    const request = await playwright.request.newContext({ baseURL: app.baseURL });
    try {
      const response = await request.post("/api/sessions", {
        data: { password: app.password },
      });
      if (!response.ok()) {
        throw new Error(
          `login failed: ${response.status()} ${response.statusText()}\n${await response.text()}`,
        );
      }
      await use(await request.storageState());
    } finally {
      await request.dispose();
    }
  },

  // `request` carries the same session cookie as `page`, so API seeding and UI
  // assertions share one login.
  api: async ({ request }, use) => {
    const api: Api = {
      request,
      createGroup: (name) =>
        data<Group>(request.post("/api/groups", { data: { name } })),
      createFeed: (input) =>
        data<Feed>(
          request.post("/api/feeds", {
            data: {
              group_id: input.groupId,
              link: input.link,
              name: input.name,
              site_url: input.siteUrl,
            },
          }),
        ),
      listFeeds: () => data<Feed[]>(request.get("/api/feeds")),
      refreshFeed: async (feedId) => {
        const response = await request.post(`/api/feeds/${feedId}/refresh`);
        if (!response.ok()) {
          throw new Error(
            `refresh feed ${feedId} failed: ${response.status()} ${await response.text()}`,
          );
        }
        // The refresh runs in the background; poll the feed's
        // `fetch_state.last_checked_at` (via `listFeeds`) to see it land.
      },
      listItems: (feedId) =>
        data<Item[]>(
          request.get("/api/items", {
            params: { feed_id: feedId, limit: 100 },
          }),
        ),
      markItemsRead: async (ids) => {
        const response = await request.patch("/api/items/-/read", {
          data: { ids },
        });
        if (!response.ok()) {
          throw new Error(
            `mark items read failed: ${response.status()} ${await response.text()}`,
          );
        }
      },
      getSettings: () => data<Settings>(request.get("/api/settings")),
      setAutoMarkRead: async (option) => {
        const response = await request.patch("/api/settings", {
          data: { auto_mark_read: option },
        });
        if (!response.ok()) {
          throw new Error(
            `set auto_mark_read failed: ${response.status()} ${await response.text()}`,
          );
        }
      },
    };
    await use(api);
  },

  seedFeed: async ({ api, feedServer }, use) => {
    await use(async ({ fixture, name, group, groupName = "Reading" }) => {
      const targetGroup = group ?? (await api.createGroup(groupName));
      const feed = await api.createFeed({
        groupId: targetGroup.id,
        name,
        link: feedServer.url(fixture.path),
      });
      // The first pull runs in the background; waiting for it keeps specs from
      // racing the seed's article count.
      await expect
        .poll(() => api.listItems(feed.id), { timeout: pullTimeoutMs })
        .toHaveLength(fixture.itemCount);
      // Re-read the feed so callers see the post-pull counts and check time.
      const seeded = (await api.listFeeds()).find(
        (candidate) => candidate.id === feed.id,
      );
      if (!seeded) {
        throw new Error(`feed ${feed.id} disappeared after its first pull`);
      }
      return {
        group: targetGroup,
        feed: seeded,
        fixture,
      };
    });
  },

  feedServer: async ({}, use) => {
    const { server, close } = await startFeedServer();
    try {
      await use(server);
    } finally {
      await close();
    }
  },

  // A render error is a product bug even when the assertions still pass, so
  // fail the test and report every message that reached the page.
  pageErrors: [
    async ({ page }, use) => {
      const messages: string[] = [];
      page.on("pageerror", (error) => messages.push(error.message));
      await use();
      if (messages.length > 0) {
        throw new Error(`page error(s):\n${messages.join("\n")}`);
      }
    },
    { auto: true },
  ],
});

/** Check time of a feed's latest pull; 0 until the first pull is recorded. */
export async function lastCheckedAt(api: Api, feedId: number): Promise<number> {
  const feeds = await api.listFeeds();
  return (
    feeds.find((feed) => feed.id === feedId)?.fetch_state.last_checked_at ?? 0
  );
}

/**
 * Waits until the clock has crossed the feed's last check second and returns
 * that baseline. `last_checked_at` has one-second resolution, so a pull that
 * finishes in the same second as its baseline is indistinguishable from no pull;
 * call this before starting or releasing a pull the test needs to observe.
 */
export async function waitPastBaseline(
  api: Api,
  feedId: number,
): Promise<number> {
  const baseline = await lastCheckedAt(api, feedId);
  await expect
    .poll(() => Math.floor(Date.now() / 1000), { timeout: pullTimeoutMs })
    .toBeGreaterThan(baseline);
  return baseline;
}

async function data<T>(responsePromise: Promise<APIResponse>): Promise<T> {
  const response = await responsePromise;
  if (!response.ok()) {
    throw new Error(
      `${response.url()} failed: ${response.status()} ${await response.text()}`,
    );
  }
  const body = (await response.json()) as { data: T };
  return body.data;
}

type APIResponse = Awaited<ReturnType<APIRequestContext["get"]>>;

async function waitForReady(
  baseURL: string,
  child: ChildProcess,
  output: ProcessOutput,
): Promise<void> {
  let spawnError: Error | undefined;
  child.on("error", (error) => {
    spawnError = error;
  });

  const deadline = Date.now() + readinessTimeoutMs;
  while (Date.now() < deadline) {
    if (spawnError) {
      throw new Error(
        `failed to start fusion: ${spawnError.message}\n` +
          "build it with ./scripts.sh test-e2e or set FUSION_E2E_BIN",
      );
    }
    if (child.exitCode !== null || child.signalCode !== null) {
      throw new Error(`fusion exited before becoming ready\n\n${output.read()}`);
    }

    try {
      const response = await fetch(`${baseURL}/api/auth/methods`, {
        signal: AbortSignal.timeout(1_000),
      });
      if (response.ok) {
        return;
      }
    } catch {
      // The server is not listening yet.
    }
    await delay(100);
  }

  throw new Error(
    `fusion did not become ready at ${baseURL} within ${readinessTimeoutMs}ms\n\n${output.read()}`,
  );
}

async function stopProcess(child: ChildProcess): Promise<void> {
  if (child.exitCode !== null || child.signalCode !== null) {
    return;
  }

  await new Promise<void>((resolve) => {
    const killTimer = setTimeout(() => child.kill("SIGKILL"), shutdownTimeoutMs);
    child.once("exit", () => {
      clearTimeout(killTimer);
      resolve();
    });
    child.kill("SIGTERM");
  });
}

async function getFreePort(): Promise<number> {
  const server = createServer();
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      server.off("error", reject);
      resolve();
    });
  });

  const address = server.address();
  await new Promise<void>((resolve, reject) => {
    server.close((error) => (error ? reject(error) : resolve()));
  });

  if (!address || typeof address === "string") {
    throw new Error("could not allocate a free port");
  }
  return address.port;
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

class ProcessOutput {
  private readonly maxLength = 256 * 1024;
  private readonly decoder = new StringDecoder("utf8");
  private output = "";

  append(chunk: Buffer): void {
    this.output += this.decoder.write(chunk);
    if (this.output.length > this.maxLength) {
      this.output = this.output.slice(-this.maxLength);
    }
  }

  read(): string {
    return this.output;
  }
}
