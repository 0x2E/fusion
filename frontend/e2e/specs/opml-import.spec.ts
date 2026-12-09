import { expect, test } from "../fixtures/app";
import type { Feed } from "../../src/lib/api/types";

function buildOpml(outlines: Array<{ title: string; xmlUrl: string }>): string {
  const items = outlines
    .map(
      ({ title, xmlUrl }) =>
        `    <outline type="rss" text="${title}" title="${title}" xmlUrl="${xmlUrl}" />`,
    )
    .join("\n");

  return `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <head>
    <title>Fusion E2E subscriptions</title>
  </head>
  <body>
${items}
  </body>
</opml>`;
}

test("imports the valid feeds of an OPML file and reports the invalid ones", async ({
  page,
  api,
  feedServer,
}) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(error.message));

  await page.goto("/feeds");
  await page.getByRole("button", { name: "Import", exact: true }).click();

  const dialog = page.getByRole("dialog", { name: "Import OPML" });
  await expect(dialog).toBeVisible();

  // The fixture feed server is per test, so the document is built rather than
  // taken from disk.
  const opml = buildOpml([
    { title: "Valid RSS", xmlUrl: feedServer.url("/rss.xml") },
    { title: "Valid Atom", xmlUrl: feedServer.url("/atom.xml") },
    { title: "Broken Feed", xmlUrl: "not-a-url" },
  ]);
  await dialog.getByLabel("Import OPML").setInputFiles({
    name: "subscriptions.opml",
    mimeType: "text/x-opml",
    buffer: Buffer.from(opml, "utf8"),
  });
  await dialog.getByRole("button", { name: "Import", exact: true }).click();

  // A single invalid link must not abort the import (ddacf01, #291): the
  // dialog ends on a result view naming each failed link and its reason. The
  // import makes several round trips, so give it more than the default 5s.
  await expect(dialog.getByText("Import finished")).toBeVisible({
    timeout: 15_000,
  });
  await expect(dialog.getByText("Imported 2 feeds, 1 failed")).toBeVisible();
  await expect(dialog.getByText(/invalid URL not-a-url/)).toBeVisible();

  await dialog.getByRole("button", { name: "Done" }).click();
  await expect(dialog).toBeHidden();

  const main = page.getByRole("main");
  await expect(main.getByText("Valid RSS")).toBeVisible();
  await expect(main.getByText("Valid Atom")).toBeVisible();
  await expect(main.getByText("Feeds: 2")).toBeVisible();
  await expect(main.getByText("Broken Feed")).toBeHidden();

  // The imported feeds are listed before their initial pulls; the counts must
  // move on their own once the pulls land, without a reload.
  await expect(main.getByText("4 articles")).toBeVisible({ timeout: 15_000 });
  await expect(main.getByText("3 articles")).toBeVisible();

  // An imported feed is only usable once its initial pull has run, which the
  // rows above cannot show.
  const feedsResponse = await api.request.get("/api/feeds");
  expect(feedsResponse.ok()).toBe(true);
  const { data: feeds } = (await feedsResponse.json()) as { data: Feed[] };
  const imported = feeds.find((feed) => feed.name === "Valid RSS");
  if (!imported) {
    throw new Error("imported feed is missing from GET /api/feeds");
  }
  await expect
    .poll(async () => (await api.listItems(imported.id)).length, {
      timeout: 15_000,
    })
    .toBe(4);

  expect(pageErrors).toEqual([]);
});
