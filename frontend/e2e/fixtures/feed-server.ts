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
   * Delay responses for `pathname` by `ms` (0 restores an immediate response)
   * so a test can simulate an origin slow enough for the pull to outlive the
   * request that triggered it.
   */
  setDelay(pathname: string, ms: number): void;
}

export interface StartedFeedServer {
  server: FeedServer;
  close(): Promise<void>;
}

type Route = {
  body: string;
  contentType: string;
};

export async function startFeedServer(): Promise<StartedFeedServer> {
  const overrides = new Map<string, Route>();
  const delays = new Map<string, number>();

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
      const route = overrides.get(pathname) ?? (await readFixture(pathname));
      if (!route) {
        response.writeHead(404, {
          "Cache-Control": "no-store",
          "Content-Type": "text/plain; charset=utf-8",
        });
        response.end("not found");
        return;
      }

      const delayMs = delays.get(pathname) ?? 0;
      if (delayMs > 0) {
        await delay(delayMs);
      }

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
      setDelay: (pathname, ms) => {
        delays.set(normalizePath(pathname), ms);
      },
    },
    close: () =>
      new Promise<void>((resolve, reject) => {
        httpServer.close((error) => (error ? reject(error) : resolve()));
        // Fusion keeps HTTP connections alive between pulls; without this the
        // server would wait for them and hang teardown.
        httpServer.closeAllConnections();
      }),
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

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function xmlContentType(filePath: string): string {
  return path.extname(filePath) === ".opml"
    ? "text/x-opml; charset=utf-8"
    : "application/xml; charset=utf-8";
}
