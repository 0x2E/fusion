import { expect, pullTimeoutMs, test } from "../fixtures/app";
import { atomFeed, rssFeed } from "../fixtures/feeds";

const importedFeeds = [
  { title: "Valid RSS", fixture: rssFeed },
  { title: "Valid Atom", fixture: atomFeed },
];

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
  await page.goto("/feeds");
  await page.getByRole("button", { name: "Import", exact: true }).click();

  const dialog = page.getByRole("dialog", { name: "Import OPML" });
  await expect(dialog).toBeVisible();

  // The fixture feed server is per test, so the document is built rather than
  // taken from disk.
  const opml = buildOpml([
    ...importedFeeds.map(({ title, fixture }) => ({
      title,
      xmlUrl: feedServer.url(fixture.path),
    })),
    { title: "Broken Feed", xmlUrl: "not-a-url" },
  ]);
  await dialog.getByLabel("Import OPML").setInputFiles({
    name: "subscriptions.opml",
    mimeType: "text/x-opml",
    buffer: Buffer.from(opml, "utf8"),
  });
  await dialog.getByRole("button", { name: "Import", exact: true }).click();

  // A single invalid link must not abort the import: the dialog ends on a
  // result view naming each failed link and its reason. The import makes
  // several round trips, so allow the shared pull timeout.
  await expect(dialog.getByText("Import finished")).toBeVisible({
    timeout: pullTimeoutMs,
  });
  await expect(
    dialog.getByText(`Imported ${importedFeeds.length} feeds, 1 failed`),
  ).toBeVisible();
  await expect(dialog.getByText(/invalid URL not-a-url/)).toBeVisible();

  await dialog.getByRole("button", { name: "Done" }).click();
  await expect(dialog).toBeHidden();

  const main = page.getByRole("main");
  for (const { title } of importedFeeds) {
    await expect(main.getByText(title)).toBeVisible();
  }
  await expect(main.getByText(`Feeds: ${importedFeeds.length}`)).toBeVisible();
  await expect(main.getByText("Broken Feed")).toBeHidden();

  // The imported feeds are listed before their initial pulls; the counts must
  // move on their own once the pulls land, without a reload.
  for (const { fixture } of importedFeeds) {
    await expect(
      main.getByText(`${fixture.itemCount} articles`),
    ).toBeVisible({ timeout: pullTimeoutMs });
  }

  // An imported feed is only usable once its initial pull has run, which the
  // rows above cannot show.
  const imported = (await api.listFeeds()).find(
    (feed) => feed.name === importedFeeds[0].title,
  );
  if (!imported) {
    throw new Error("imported feed is missing from GET /api/feeds");
  }
  await expect
    .poll(() => api.listItems(imported.id), { timeout: pullTimeoutMs })
    .toHaveLength(rssFeed.itemCount);
});
