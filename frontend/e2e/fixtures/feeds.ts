import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

// What each fixture feed publishes. Specs build counts, title matchers and UI
// copy ("4 articles", "Unread 4") from these instead of repeating literals.
export interface FeedFixture {
  /** Path the fixture feed server serves the feed on. */
  path: string;
  /** Items a single pull publishes. */
  itemCount: number;
  /** Matches every item title the feed publishes. */
  titlePattern: RegExp;
}

export const rssFeed: FeedFixture = {
  path: "/rss.xml",
  itemCount: 4,
  titlePattern: /^RSS item/,
};

export const atomFeed: FeedFixture = {
  path: "/atom.xml",
  itemCount: 3,
  titlePattern: /^Atom item/,
};

/** What `/rss.xml` serves after the refresh fixture replaces it. */
export const refreshedRssFeed = {
  ...rssFeed,
  itemCount: rssFeed.itemCount + 1,
  titlePattern: /^(RSS|Refresh) item/,
  /** Title of the item only the refreshed body publishes. */
  newItemTitle: "Refresh item five",
};

export async function readRefreshedRssFeed(): Promise<string> {
  return readFile(
    fileURLToPath(new URL("./feeds/refresh-updated.xml", import.meta.url)),
    "utf8",
  );
}
