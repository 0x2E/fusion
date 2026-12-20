// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { processArticleContent } from "./content";

const ARTICLE_URL = "https://example.com/blog/post";

// `null` renders without an article URL (an omitted argument would pick the
// default).
function render(html: string, articleUrl: string | null = ARTICLE_URL) {
  const container = document.createElement("div");
  container.innerHTML = processArticleContent(html, articleUrl ?? undefined);
  return container;
}

describe("processArticleContent: XSS", () => {
  it("drops script and other active elements", () => {
    const out = render(
      '<p>safe</p><script>alert(1)</script><iframe src="https://evil.example"></iframe><style>p{}</style>',
    );

    expect(out.innerHTML).toBe("<p>safe</p>");
  });

  it("strips inline event handlers", () => {
    const out = render(
      '<p onclick="alert(1)">x</p><img src="https://example.com/a.png" onerror="alert(2)"><a href="https://example.com" onmouseover="alert(3)">l</a>',
    );

    for (const el of out.querySelectorAll("*")) {
      expect(el.getAttributeNames().filter((n) => n.startsWith("on"))).toEqual(
        [],
      );
    }
    expect(out.querySelector("img")).not.toBeNull();
  });

  it("strips data-* and style attributes", () => {
    const out = render(
      '<p data-id="1" data-track="x" style="color:red">x</p><a href="https://example.com" data-ping="1">l</a>',
    );

    expect(out.querySelector("p")?.getAttributeNames()).toEqual([]);
    expect(out.querySelector("a")?.hasAttribute("data-ping")).toBe(false);
  });

  it("returns an empty string for empty input", () => {
    expect(processArticleContent("", ARTICLE_URL)).toBe("");
  });
});

describe("processArticleContent: anchors", () => {
  it("resolves relative hrefs against the article URL", () => {
    const out = render('<a href="/other">a</a><a href="sibling">b</a>');
    const [root, sibling] = out.querySelectorAll("a");

    expect(root.getAttribute("href")).toBe("https://example.com/other");
    expect(sibling.getAttribute("href")).toBe("https://example.com/blog/sibling");
  });

  it("opens links in a new tab without leaking the opener", () => {
    const out = render(
      '<a href="https://other.example/x" target="_self" rel="nofollow">a</a>',
    );
    const anchor = out.querySelector("a");

    expect(anchor?.getAttribute("href")).toBe("https://other.example/x");
    expect(anchor?.getAttribute("target")).toBe("_blank");
    expect(anchor?.getAttribute("rel")).toBe("noopener noreferrer");
  });

  it.each([
    "javascript:alert(1)",
    "data:text/html,<script>alert(1)</script>",
    "mailto:someone@example.com",
    "ftp://example.com/file",
  ])("removes the unsafe href %s together with target and rel", (href) => {
    const out = render(
      `<a href="${href}" target="_blank" rel="noopener">text</a>`,
    );
    const anchor = out.querySelector("a");

    expect(anchor?.textContent).toBe("text");
    expect(anchor?.getAttributeNames()).toEqual([]);
  });

  it("drops a relative href when the article URL is missing or unsafe", () => {
    for (const articleUrl of [null, "javascript:alert(1)", "not a url"]) {
      const out = render('<a href="/other">a</a>', articleUrl);

      expect(out.querySelector("a")?.hasAttribute("href")).toBe(false);
    }
  });
});

describe("processArticleContent: images", () => {
  it("resolves relative src against the article URL", () => {
    const out = render('<img src="/img/a.png"><img src="b.png">');
    const [first, second] = out.querySelectorAll("img");

    expect(first.getAttribute("src")).toBe("https://example.com/img/a.png");
    expect(second.getAttribute("src")).toBe(
      "https://example.com/blog/b.png",
    );
  });

  it("keeps alt and title on a normal image", () => {
    const out = render('<img src="https://example.com/a.png" alt="A" title="T">');
    const img = out.querySelector("img");

    expect(img?.getAttribute("alt")).toBe("A");
    expect(img?.getAttribute("title")).toBe("T");
  });

  it("does not leak the declared dimensions onto a surviving image", () => {
    const out = render(
      '<img src="https://example.com/a.png" width="600" height="400">',
    );
    const img = out.querySelector("img");

    expect(img).not.toBeNull();
    expect(img?.hasAttribute("width")).toBe(false);
    expect(img?.hasAttribute("height")).toBe(false);
  });

  it.each([
    "javascript:alert(1)",
    "data:image/png;base64,iVBORw0KGgo=",
    "ftp://example.com/a.png",
  ])("removes an image with the unsafe src %s", (src) => {
    expect(render(`<img src="${src}">`).querySelector("img")).toBeNull();
  });

  it("removes an image without a src", () => {
    expect(render('<img alt="x">').querySelector("img")).toBeNull();
  });

  it.each([
    "https://feeds.feedburner.com/~r/site/~4/abc",
    "https://ad.doubleclick.net/ad.gif",
    "https://example.com/pixel.gif",
    "https://example.com/pixel/1.png",
    "https://example.com/beacon.png",
    "https://example.com/track.gif",
    "https://example.com/open.gif",
    "https://mail.google.com/mail/u/0/pixel?id=1",
    "https://example.com/emailtracking/x.png",
  ])("removes the tracker image %s", (src) => {
    expect(render(`<img src="${src}">`).querySelector("img")).toBeNull();
  });

  it("keeps images whose URL only resembles a tracker", () => {
    const out = render(
      '<img src="https://example.com/pixels/cat.png"><img src="https://example.com/opening.png"><img src="https://example.com/tracking-guide.png">',
    );

    expect(out.querySelectorAll("img")).toHaveLength(3);
  });

  it.each([
    ["1", "1"],
    ["0", "0"],
    ["1", "0"],
    ["0", "1"],
  ])("removes a %sx%s tracking pixel", (width, height) => {
    const out = render(
      `<p>text</p><img src="https://example.com/real-looking.png" width="${width}" height="${height}">`,
    );

    expect(out.querySelector("img")).toBeNull();
    expect(out.textContent).toBe("text");
  });

  it.each([
    ['width="1"', ""],
    ['width="1"', 'height="100"'],
    ['width="2"', 'height="2"'],
    ['width="10"', 'height="10"'],
  ])("keeps an image declared as %s %s", (width, height) => {
    const out = render(
      `<img src="https://example.com/a.png" ${width} ${height}>`,
    );

    expect(out.querySelector("img")).not.toBeNull();
  });

  it("does not remember a tracking pixel across calls", () => {
    render('<img src="https://example.com/a.png" width="1" height="1">');

    const out = render('<img src="https://example.com/a.png">');

    expect(out.querySelector("img")).not.toBeNull();
  });
});

describe("processArticleContent: empty wrapper pruning", () => {
  it("removes empty and whitespace-only blocks, including nested ones", () => {
    const out = render(
      "<p></p><div> \n </div><div><p></p><span> </span></div><p>kept</p>",
    );

    expect(out.innerHTML).toBe("<p>kept</p>");
  });

  it("keeps line breaks and rules", () => {
    const out = render("<p>a<br>b</p><hr>");

    expect(out.querySelector("br")).not.toBeNull();
    expect(out.querySelector("hr")).not.toBeNull();
  });

  it("keeps wrappers that contain an image", () => {
    const out = render(
      '<p><img src="https://example.com/a.png"></p><div><span><img src="https://example.com/b.png"></span></div>',
    );

    expect(out.querySelectorAll("img")).toHaveLength(2);
    expect(out.querySelector("p")).not.toBeNull();
    expect(out.querySelector("div > span")).not.toBeNull();
  });

  it("prunes a wrapper whose only image was a removed tracker", () => {
    const out = render(
      '<p><img src="https://example.com/a.png" width="1" height="1"></p><p>kept</p>',
    );

    expect(out.innerHTML).toBe("<p>kept</p>");
  });

  it("keeps empty table cells and list items next to filled ones", () => {
    const out = render(
      "<table><tbody><tr><td>a</td><td></td><th></th></tr></tbody></table><ul><li>a</li><li></li></ul>",
    );

    expect(out.querySelectorAll("td")).toHaveLength(2);
    expect(out.querySelectorAll("th")).toHaveLength(1);
    expect(out.querySelectorAll("li")).toHaveLength(2);
  });

  it("keeps an empty summary so the details stay openable", () => {
    const out = render(
      "<details><summary></summary><p>hidden content</p></details>",
    );

    expect(out.querySelector("details > summary")).not.toBeNull();
    expect(out.querySelector("details")?.textContent).toBe("hidden content");
  });
});
