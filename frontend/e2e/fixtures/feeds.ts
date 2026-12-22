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

/** Titles and guids of the `rssFeed` items that specs address directly. */
export const rssItems = {
  one: { title: "RSS item one", guid: "rss-item-one" },
  two: { title: "RSS item two", guid: "rss-item-two" },
  unsafe: { title: "RSS item with unsafe HTML", guid: "rss-item-unsafe" },
  four: { title: "RSS item four", guid: "rss-item-four" },
};

/**
 * One article whose link matches the first item of `rssFeed`, so starring it
 * exercises bookmark identity across two feeds.
 */
export const sharedLinkFeed: FeedFixture = {
  path: "/shared-link.xml",
  itemCount: 1,
  titlePattern: /^Shared link item$/,
};

/**
 * One item whose link points at a readable article page served by the fixture
 * server, so a pull with full-content fetching replaces the excerpt.
 */
export const fullContentFeed: FeedFixture = {
  path: "/full-content.xml",
  itemCount: 1,
  titlePattern: /^Full content item$/,
};

/** Body text that only the article page serves, not the feed excerpt. */
export const fullContentArticleText =
  "This paragraph exists only on the article page";

export const atomFeed: FeedFixture = {
  path: "/atom.xml",
  itemCount: 2,
  titlePattern: /^Atom item/,
};

/**
 * One item more than the default "Articles per load", so the second page holds
 * exactly the oldest item and loading it crosses a page boundary.
 */
export const orderedFeed: FeedFixture = {
  path: "/ordered.xml",
  itemCount: 11,
  titlePattern: /^Ordered item/,
};

/** Every item title the ordered feed publishes, oldest first. */
export const orderedFeedTitles = Array.from(
  { length: orderedFeed.itemCount },
  (_, index) => `Ordered item ${index + 1}`,
);

/**
 * Two articles, each taller than the reader, so scrolling one and moving to
 * the next shows whether the reader keeps the old scroll offset.
 */
export const longFeed: FeedFixture = {
  path: "/long.xml",
  itemCount: 2,
  titlePattern: /^Long article/,
};

/** Titles of the `longFeed` items, newest first. */
export const longFeedTitles = ["Long article one", "Long article two"];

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

// The rules fixture has one title a `sponsored` pattern matches and two it does
// not, so a match rule and a "does not match" rule see different counts.
export const rulesFeed: FeedFixture & { matchedItemCount: number } = {
  path: "/rules.xml",
  itemCount: 3,
  matchedItemCount: 1,
  titlePattern: /^(Rules|Sponsored)/,
};

/** Pattern the rules specs type into the editor and seed through the API. */
export const sponsoredPattern = "sponsored";

/** Title in `rulesFeed` that `sponsoredPattern` matches. */
export const sponsoredItemTitle = "Sponsored deal of the day";

/** Titles in `rulesFeed` that `sponsoredPattern` does not match. */
export const unmatchedRulesTitles = ["Rules item one", "Rules item two"];

/** What `/rules.xml` serves after the rules fixture replaces it. */
export const refreshedRulesFeed = {
  ...rulesFeed,
  itemCount: rulesFeed.itemCount + 2,
  matchedItemCount: rulesFeed.matchedItemCount + 1,
  /** Of the items only the refreshed body publishes, how many match. */
  newMatchedItemCount: 1,
  /** Matching title only the refreshed body publishes. */
  newMatchedItemTitle: "Sponsored launch offer",
  /** Non-matching title only the refreshed body publishes. */
  newOtherItemTitle: "Rules item three",
};

export async function readRefreshedRulesFeed(): Promise<string> {
  return readFile(
    fileURLToPath(new URL("./feeds/rules-updated.xml", import.meta.url)),
    "utf8",
  );
}
