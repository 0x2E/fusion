import { readFile } from "node:fs/promises";
import { createServer } from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

const feedsDir = fileURLToPath(new URL("./feeds/", import.meta.url));

// Serves the static fixture feeds over HTTP so the fusion process can pull
// them like any other feed. Tests may replace a path's body at runtime to
// simulate a feed update between refreshes.
export interface FeedServer {
  /** Absolute URL for a fixture path, e.g. `feedServer.url("/rss.xml")`. */
  url(pathname: string): string;
  /** Replace what `pathname` serves for the rest of this test. */
  setContent(pathname: string, body: string, contentType?: string): void;
  /**
   * Park requests for `pathname` until the test releases them. Holding the
   * origin makes a background pull observable: the test asserts the UI before
   * the pull lands, releases it, and asserts the UI after.
   */
  hold(pathname: string): HeldOrigin;
  /** Number of requests received for `pathname` since the server started. */
  requestCount(pathname: string): number;
}

export interface HeldOrigin {
  /** Resolves once a request for the held path is waiting on the origin. */
  waitForRequest(): Promise<void>;
  /** Releases the oldest waiting request; later requests stay parked. */
  releaseNext(): void;
  /**
   * Releases every request waiting right now and keeps holding the path, so
   * requests arriving later park again. Lets a test pass setup traffic (such
   * as discovery probes) without assuming how many requests it makes.
   */
  releaseWaiting(): void;
  /** Releases every waiting request and stops holding the path. */
  release(): void;
}

export interface StartedFeedServer {
  server: FeedServer;
  close(): Promise<void>;
}

type Route = {
  body: string;
  contentType: string;
};

type Hold = HeldOrigin & {
  isActive(): boolean;
  park(): Promise<void>;
  dispose(): void;
};

export async function startFeedServer(): Promise<StartedFeedServer> {
  const overrides = new Map<string, Route>();
  const holds = new Map<string, Hold>();
  const requestCounts = new Map<string, number>();

  const httpServer = createServer(async (request, response) => {
    try {
      if (request.method !== "GET" && request.method !== "HEAD") {
        response.writeHead(405, {
          Allow: "GET, HEAD",
          "Content-Type": "text/plain; charset=utf-8",
        });
        response.end("method not allowed");
        return;
      }

      const pathname = normalizePath(request.url ?? "/");
      requestCounts.set(pathname, (requestCounts.get(pathname) ?? 0) + 1);
      const route = overrides.get(pathname) ?? (await readFixture(pathname));
      if (!route) {
        response.writeHead(404, {
          "Cache-Control": "no-store",
          "Content-Type": "text/plain; charset=utf-8",
        });
        response.end("not found");
        return;
      }

      // Hold only paths that actually serve a fixture; discovery probes many
      // 404 paths and those must not queue up as held requests.
      await holds.get(pathname)?.park();

      const body = Buffer.from(route.body);
      response.writeHead(200, {
        "Cache-Control": "no-store",
        "Content-Length": body.byteLength,
        "Content-Type": route.contentType,
      });
      response.end(request.method === "HEAD" ? undefined : body);
    } catch (error) {
      response.writeHead(500, {
        "Cache-Control": "no-store",
        "Content-Type": "text/plain; charset=utf-8",
      });
      response.end(error instanceof Error ? error.message : String(error));
    }
  });

  await new Promise<void>((resolve, reject) => {
    httpServer.once("error", reject);
    httpServer.listen(0, "127.0.0.1", () => {
      httpServer.off("error", reject);
      resolve();
    });
  });

  const address = httpServer.address();
  if (!address || typeof address === "string") {
    throw new Error("feed server did not bind to a TCP port");
  }
  const origin = `http://127.0.0.1:${address.port}`;

  return {
    server: {
      url: (pathname) => `${origin}${normalizePath(pathname)}`,
      setContent: (pathname, body, contentType = xmlContentType(pathname)) => {
        overrides.set(normalizePath(pathname), { body, contentType });
      },
      hold: (pathname) => {
        const normalized = normalizePath(pathname);
        let hold = holds.get(normalized);
        // A released hold stays inactive, so holding the path again (e.g. for a
        // second refresh in one test) needs a fresh one.
        if (!hold?.isActive()) {
          hold = createHold(normalized);
          holds.set(normalized, hold);
        }
        return hold;
      },
      requestCount: (pathname) =>
        requestCounts.get(normalizePath(pathname)) ?? 0,
    },
    close: () =>
      new Promise<void>((resolve, reject) => {
        // Release parked pulls first so their handlers can finish instead of
        // keeping sockets open while the server shuts down.
        for (const hold of holds.values()) {
          hold.dispose();
        }
        httpServer.close((error) => (error ? reject(error) : resolve()));
        // Fusion keeps HTTP connections alive between pulls; without this the
        // server would wait for them and hang teardown.
        httpServer.closeAllConnections();
      }),
  };
}

function createHold(pathname: string): Hold {
  let active = true;
  const parked: Array<() => void> = [];
  const waiters: Array<() => void> = [];

  const releaseParked = () => {
    for (const release of parked.splice(0)) {
      release();
    }
    for (const wake of waiters.splice(0)) {
      wake();
    }
  };

  return {
    isActive: () => active,
    async park() {
      if (!active) {
        return;
      }
      await new Promise<void>((resolve) => {
        parked.push(resolve);
        for (const wake of waiters.splice(0)) {
          wake();
        }
      });
    },
    async waitForRequest() {
      if (parked.length > 0) {
        return;
      }
      if (!active) {
        throw new Error(`hold on ${pathname} was released before a request arrived`);
      }
      await new Promise<void>((resolve) => waiters.push(resolve));
      if (!active && parked.length === 0) {
        throw new Error(`hold on ${pathname} was released before a request arrived`);
      }
    },
    releaseNext() {
      const release = parked.shift();
      if (!release) {
        throw new Error(`no request is waiting on the hold for ${pathname}`);
      }
      release();
    },
    releaseWaiting() {
      for (const release of parked.splice(0)) {
        release();
      }
    },
    release() {
      active = false;
      releaseParked();
    },
    dispose() {
      active = false;
      releaseParked();
    },
  };
}

async function readFixture(pathname: string): Promise<Route | null> {
  const filePath = path.resolve(feedsDir, `.${pathname}`);
  const relativePath = path.relative(feedsDir, filePath);
  if (relativePath.startsWith("..") || path.isAbsolute(relativePath)) {
    return null;
  }

  try {
    return {
      body: await readFile(filePath, "utf8"),
      contentType: xmlContentType(filePath),
    };
  } catch {
    return null;
  }
}

function normalizePath(pathname: string): string {
  const pathnameWithoutQuery = pathname.split(/[?#]/, 1)[0];
  return pathnameWithoutQuery.startsWith("/")
    ? pathnameWithoutQuery
    : `/${pathnameWithoutQuery}`;
}

function xmlContentType(filePath: string): string {
  return path.extname(filePath) === ".opml"
    ? "text/x-opml; charset=utf-8"
    : "application/xml; charset=utf-8";
}
