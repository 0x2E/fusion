// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import type { Feed, Group } from "./api/types";
import { generateOPML, parseOPML } from "./opml";

function opml(body: string): string {
  return `<?xml version="1.0" encoding="UTF-8"?><opml version="2.0"><head><title>t</title></head><body>${body}</body></opml>`;
}

describe("parseOPML", () => {
  it("reads flat feeds", () => {
    const feeds = parseOPML(
      opml(
        '<outline type="rss" title="A" xmlUrl="https://a.example/feed.xml" htmlUrl="https://a.example"/>' +
          '<outline type="rss" title="B" xmlUrl="https://b.example/feed.xml"/>',
      ),
    );

    expect(feeds).toEqual([
      {
        name: "A",
        link: "https://a.example/feed.xml",
        siteUrl: "https://a.example",
        groupName: undefined,
      },
      {
        name: "B",
        link: "https://b.example/feed.xml",
        siteUrl: undefined,
        groupName: undefined,
      },
    ]);
  });

  it("assigns feeds to the group outline that contains them", () => {
    const feeds = parseOPML(
      opml(
        '<outline text="News"><outline title="A" xmlUrl="https://a.example/f"/><outline title="B" xmlUrl="https://b.example/f"/></outline>' +
          '<outline title="C" xmlUrl="https://c.example/f"/>',
      ),
    );

    expect(feeds.map((f) => [f.name, f.groupName])).toEqual([
      ["A", "News"],
      ["B", "News"],
      ["C", undefined],
    ]);
  });

  it("uses the nearest group name for nested outlines", () => {
    const feeds = parseOPML(
      opml(
        '<outline title="Tech"><outline title="Dev"><outline title="A" xmlUrl="https://a.example/f"/></outline>' +
          '<outline><outline title="B" xmlUrl="https://b.example/f"/></outline></outline>',
      ),
    );

    // The unnamed inner outline inherits the outer group's name.
    expect(feeds.map((f) => [f.name, f.groupName])).toEqual([
      ["A", "Dev"],
      ["B", "Tech"],
    ]);
  });

  it("names a feed by title, then text, then its URL", () => {
    const feeds = parseOPML(
      opml(
        '<outline title="Title" text="Text" xmlUrl="https://a.example/f"/>' +
          '<outline text="Text" xmlUrl="https://b.example/f"/>' +
          '<outline xmlUrl="https://c.example/f"/>',
      ),
    );

    expect(feeds.map((f) => f.name)).toEqual([
      "Title",
      "Text",
      "https://c.example/f",
    ]);
  });

  it("trims the site URL and drops a blank one", () => {
    const feeds = parseOPML(
      opml(
        '<outline title="A" xmlUrl="https://a.example/f" htmlUrl="  https://a.example  "/>' +
          '<outline title="B" xmlUrl="https://b.example/f" htmlUrl="   "/>',
      ),
    );

    expect(feeds.map((f) => f.siteUrl)).toEqual(["https://a.example", undefined]);
  });

  it("skips outlines that are neither a feed nor a group of feeds", () => {
    const feeds = parseOPML(
      opml('<outline title="Empty group"/><outline title="Also empty"></outline>'),
    );

    expect(feeds).toEqual([]);
  });

  it("returns no feeds for a document without a body", () => {
    expect(
      parseOPML('<?xml version="1.0"?><opml version="2.0"><head/></opml>'),
    ).toEqual([]);
  });

  it.each([
    ["unclosed tag", "<opml><body><outline xmlUrl='x'></body></opml>"],
    ["plain text", "not xml at all"],
    ["empty input", ""],
  ])("rejects malformed XML (%s)", (_name, content) => {
    expect(() => parseOPML(content)).toThrow("Invalid OPML format");
  });

  it("decodes XML entities in attribute values", () => {
    const feeds = parseOPML(
      opml(
        '<outline title="Tom &amp; Jerry &lt;3" xmlUrl="https://a.example/f?x=1&amp;y=2"/>',
      ),
    );

    expect(feeds[0].name).toBe("Tom & Jerry <3");
    expect(feeds[0].link).toBe("https://a.example/f?x=1&y=2");
  });
});

function group(id: number, name: string): Group {
  return { id, name, created_at: 0, updated_at: 0 };
}

function feed(id: number, groupId: number, overrides: Partial<Feed> = {}): Feed {
  return {
    id,
    group_id: groupId,
    name: `Feed ${id}`,
    link: `https://example.com/${id}.xml`,
    suspended: false,
    fetch_full_content: false,
    created_at: 0,
    updated_at: 0,
    fetch_state: {
      expires_at: 0,
      last_checked_at: 0,
      next_check_at: 0,
      last_http_status: 0,
      retry_after_until: 0,
      last_success_at: 0,
      last_error_at: 0,
      consecutive_failures: 0,
    },
    unread_count: 0,
    item_count: 0,
    ...overrides,
  };
}

describe("generateOPML", () => {
  it("writes a well-formed OPML 2.0 document", () => {
    const xml = generateOPML([], []);
    const doc = new DOMParser().parseFromString(xml, "text/xml");

    expect(xml.startsWith('<?xml version="1.0" encoding="UTF-8"?>')).toBe(true);
    expect(doc.querySelector("parsererror")).toBeNull();
    expect(doc.documentElement.tagName).toBe("opml");
    expect(doc.documentElement.getAttribute("version")).toBe("2.0");
    expect(doc.querySelector("head > title")?.textContent).toBe(
      "Fusion Subscriptions",
    );
    expect(doc.querySelector("head > dateCreated")?.textContent).toMatch(
      /GMT$/,
    );
    expect(doc.querySelectorAll("body > outline")).toHaveLength(0);
  });

  it("nests grouped feeds under their group and leaves ungrouped feeds at the top", () => {
    const xml = generateOPML(
      [group(1, "News")],
      [feed(1, 1), feed(2, 0), feed(3, 99)],
    );
    const doc = new DOMParser().parseFromString(xml, "text/xml");

    const top = [...doc.querySelectorAll("body > outline")];
    expect(top.map((el) => el.getAttribute("title"))).toEqual([
      "News",
      "Feed 2",
      "Feed 3",
    ]);
    expect(
      [...top[0].querySelectorAll(":scope > outline")].map((el) =>
        el.getAttribute("title"),
      ),
    ).toEqual(["Feed 1"]);
  });

  it("omits groups without feeds", () => {
    const xml = generateOPML([group(1, "Empty"), group(2, "Used")], [feed(1, 2)]);
    const doc = new DOMParser().parseFromString(xml, "text/xml");

    expect(
      [...doc.querySelectorAll("body > outline")].map((el) =>
        el.getAttribute("title"),
      ),
    ).toEqual(["Used"]);
  });

  it("writes the site URL only when the feed has one", () => {
    const xml = generateOPML(
      [],
      [
        feed(1, 0, { site_url: "https://one.example" }),
        feed(2, 0),
        feed(3, 0, { site_url: "" }),
      ],
    );
    const doc = new DOMParser().parseFromString(xml, "text/xml");

    expect(
      [...doc.querySelectorAll("body > outline")].map((el) =>
        el.getAttribute("htmlUrl"),
      ),
    ).toEqual(["https://one.example", null, null]);
  });

  it("escapes XML special characters in names and URLs", () => {
    const special = `Tom & Jerry <"quoted"> 'single'`;
    const xml = generateOPML(
      [group(1, special)],
      [
        feed(1, 1, {
          name: special,
          link: "https://example.com/f?a=1&b=2",
          site_url: "https://example.com/?x=<1>",
        }),
      ],
    );

    expect(xml).toContain("Tom &amp; Jerry &lt;&quot;quoted&quot;&gt; &apos;single&apos;");
    expect(xml).not.toContain(special);

    const doc = new DOMParser().parseFromString(xml, "text/xml");
    expect(doc.querySelector("parsererror")).toBeNull();
    const [outer] = doc.querySelectorAll("body > outline");
    expect(outer.getAttribute("title")).toBe(special);
    const inner = outer.querySelector("outline");
    expect(inner?.getAttribute("xmlUrl")).toBe("https://example.com/f?a=1&b=2");
    expect(inner?.getAttribute("htmlUrl")).toBe("https://example.com/?x=<1>");
  });
});

describe("OPML round trip", () => {
  it("parses back what it generated", () => {
    const groups = [group(1, "News & Politics"), group(2, "Empty"), group(3, "Tech")];
    const feeds = [
      feed(1, 1, { name: 'A "quoted" <feed>', site_url: "https://a.example" }),
      feed(2, 3, { name: "B" }),
      feed(3, 0, { name: "Ungrouped", site_url: "https://c.example" }),
      feed(4, 1, { name: "D & E" }),
    ];

    const parsed = parseOPML(generateOPML(groups, feeds));

    // Grouped feeds come out in group order, ungrouped ones last.
    expect(parsed).toEqual([
      {
        name: 'A "quoted" <feed>',
        link: "https://example.com/1.xml",
        siteUrl: "https://a.example",
        groupName: "News & Politics",
      },
      {
        name: "D & E",
        link: "https://example.com/4.xml",
        siteUrl: undefined,
        groupName: "News & Politics",
      },
      {
        name: "B",
        link: "https://example.com/2.xml",
        siteUrl: undefined,
        groupName: "Tech",
      },
      {
        name: "Ungrouped",
        link: "https://example.com/3.xml",
        siteUrl: "https://c.example",
        groupName: undefined,
      },
    ]);
  });
});
