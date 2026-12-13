import {
  expect,
  test,
  pullTimeoutMs,
  type Api,
  type FeedServer,
} from "../fixtures/app";
import {
  readRefreshedRulesFeed,
  refreshedRulesFeed,
  rulesFeed,
  sponsoredItemTitle,
  sponsoredPattern,
  unmatchedRulesTitles,
} from "../fixtures/feeds";

// Covers the cross-stack filter-rule paths: the feed-edit shortcut into the
// editor, applying a saved rule to stored articles, how drop and bookmark rules
// treat articles pulled after the rule was created, and the editor's
// invalid-pattern state. Read-on-pull, matching semantics and API validation
// details stay in Go and vitest.

interface RuleSeed {
  feedId: number;
  mode: "match" | "not_match";
  pattern: string;
  action: "read" | "bookmark" | "drop";
}

// Rules created before a refresh are seeded through the API, the same way the
// fixtures seed feeds; the user-facing editing paths have their own tests.
async function seedRule(api: Api, seed: RuleSeed): Promise<void> {
  const response = await api.request.post("/api/rules", {
    data: {
      feed_id: seed.feedId,
      group_id: null,
      mode: seed.mode,
      pattern: seed.pattern,
      action: seed.action,
    },
  });
  if (!response.ok()) {
    throw new Error(
      `create rule failed: ${response.status()} ${await response.text()}`,
    );
  }
}

async function lastCheckedAt(api: Api, feedId: number): Promise<number> {
  const feeds = await api.listFeeds();
  return (
    feeds.find((feed) => feed.id === feedId)?.fetch_state.last_checked_at ?? 0
  );
}

// Replaces the origin body, refreshes through the API, and waits for the pull
// to be recorded. The pull timestamp is a background result the article list
// cannot show yet, so the following UI assertions do not race the pull.
async function publishUpdatedRulesFeed(
  api: Api,
  feedServer: FeedServer,
  feedId: number,
): Promise<void> {
  feedServer.setContent(rulesFeed.path, await readRefreshedRulesFeed());
  const baseline = await lastCheckedAt(api, feedId);
  // last_checked_at has one-second resolution; let the clock cross the seed's
  // baseline so this pull's timestamp is distinguishable from it.
  await expect
    .poll(() => Math.floor(Date.now() / 1000), { timeout: pullTimeoutMs })
    .toBeGreaterThan(baseline);
  await api.refreshFeed(feedId);
  await expect
    .poll(() => lastCheckedAt(api, feedId), { timeout: pullTimeoutMs })
    .not.toBe(baseline);
}

test("creates a mark-as-read rule from a feed's edit dialog and applies it to stored articles", async ({
  page,
  seedFeed,
}) => {
  const matchedCount = rulesFeed.matchedItemCount;
  const unreadAfterApply = rulesFeed.itemCount - matchedCount;
  await seedFeed({ fixture: rulesFeed, name: "Rules Fixture" });
  await page.goto("/feeds");

  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Edit Feed" }).click();
  const editDialog = page.getByRole("dialog", { name: "Edit Feed" });
  await expect(editDialog).toBeVisible();
  await editDialog.getByRole("button", { name: "Add filter rule" }).click();
  await expect(editDialog).toBeHidden();

  // The shortcut opens the editor with the feed already selected as the scope.
  await expect(page).toHaveURL(/\/rules/);
  await expect(
    main.getByRole("button", { name: "Scope" }),
  ).toContainText("Rules Fixture");

  await main.getByRole("textbox", { name: "Title" }).fill(sponsoredPattern);
  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(
    main.getByRole("tab", { name: `Matched ${matchedCount}` }),
  ).toBeVisible();
  await expect(main.getByText(sponsoredItemTitle)).toBeVisible();

  const applySwitch = main.getByRole("switch", {
    name: /Also apply to existing articles/,
  });
  await expect(applySwitch).toBeEnabled();
  await applySwitch.click();
  await expect(applySwitch).toBeChecked();
  await expect(
    main.getByRole("switch", {
      name: `Also apply to existing articles (mark ${matchedCount} as read)`,
    }),
  ).toBeChecked();

  await main.getByRole("button", { name: "Save" }).click();

  // Applying invalidates the item and feed caches: both the total and the
  // feed's own unread count drop without a reload.
  await expect(main.getByText("Rules: 1")).toBeVisible();
  // Saving remounts the editor without a current dry run, so the applied
  // article is not offered for a second bulk change until a new dry run.
  const savedApplySwitch = main.getByRole("switch", {
    name: /Also apply to existing articles/,
  });
  await expect(savedApplySwitch).toBeDisabled();
  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(main.getByText("1 already read.")).toBeVisible();
  await expect(savedApplySwitch).toBeDisabled();
  const sidebar = page.getByRole("complementary");
  await expect(
    sidebar.getByRole("button", {
      name: `Unread ${unreadAfterApply}`,
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    sidebar.getByRole("button", {
      name: `Rules Fixture ${unreadAfterApply}`,
      exact: true,
    }),
  ).toBeVisible();

  await page
    .getByRole("button", { name: `Unread ${unreadAfterApply}`, exact: true })
    .click();
  await expect(
    main.getByRole("heading", { name: sponsoredItemTitle }),
  ).toHaveCount(0);
  for (const title of unmatchedRulesTitles) {
    await expect(main.getByRole("heading", { name: title })).toBeVisible();
  }
});

test("picks a feed scope by searching in the picker and saves the rule", async ({
  page,
  seedFeed,
}) => {
  await seedFeed({ fixture: rulesFeed, name: "Rules Fixture" });
  await page.goto("/rules");

  const main = page.getByRole("main");
  // The header and the empty list both offer "New Rule"; use the list's CTA so
  // the click cannot race the rules query finishing. Waiting first makes the
  // state deterministic.
  await expect(main.getByText("No filter rules yet.")).toBeVisible();
  await main
    .getByRole("list")
    .getByRole("button", { name: "New Rule" })
    .click();

  const scope = main.getByRole("button", { name: "Scope" });
  await expect(scope).toContainText("All feeds");
  await scope.click();

  // The picker opens with focus in its search box; typing part of the feed
  // name leaves that feed as the only choice.
  const picker = page.getByRole("dialog", { name: "Scope" });
  const search = picker.getByRole("combobox", {
    name: "Search feeds and groups...",
  });
  await expect(search).toBeFocused();
  await search.fill("fixt");
  await expect(picker.getByRole("option")).toHaveCount(1);
  await search.press("ArrowDown");
  await search.press("Enter");

  // Enter selects and closes the picker, returning focus to the trigger.
  await expect(picker).toBeHidden();
  await expect(scope).toContainText("Rules Fixture");
  await expect(scope).toBeFocused();

  // Reopening starts from an empty search, not the filter used to pick.
  await scope.click();
  await expect(search).toHaveValue("");
  await search.press("Escape");
  await expect(picker).toBeHidden();

  await main.getByRole("textbox", { name: "Title" }).fill(sponsoredPattern);
  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(
    main.getByRole("tab", { name: `Matched ${rulesFeed.matchedItemCount}` }),
  ).toBeVisible();
  await main.getByRole("button", { name: "Save" }).click();

  // The rule list row names the scope that was picked, so the saved rule is
  // recognisably scoped to the feed rather than to all feeds.
  await expect(main.getByText("Rules: 1")).toBeVisible();
  await expect(
    main.getByRole("button", { name: /Matches sponsored/ }),
  ).toContainText("Rules Fixture");
});

test("keeps a new matching article out when a drop rule is active", async ({
  page,
  api,
  feedServer,
  seedFeed,
}) => {
  const { feed } = await seedFeed({
    fixture: rulesFeed,
    name: "Rules Fixture",
  });
  await seedRule(api, {
    feedId: feed.id,
    mode: "match",
    pattern: sponsoredPattern,
    action: "drop",
  });

  await publishUpdatedRulesFeed(api, feedServer, feed.id);
  await page.goto("/all");

  const main = page.getByRole("main");
  await expect(
    main.getByRole("heading", { name: refreshedRulesFeed.newOtherItemTitle }),
  ).toBeVisible();
  await expect(
    main.getByRole("heading", { name: refreshedRulesFeed.newMatchedItemTitle }),
  ).toHaveCount(0);
  // The rule only judges new articles, so the matching article stored before
  // it was created stays in the feed.
  await expect(
    main.getByRole("heading", { name: sponsoredItemTitle }),
  ).toBeVisible();
  await expect(main.getByRole("heading", { level: 3 })).toHaveCount(
    refreshedRulesFeed.itemCount - refreshedRulesFeed.newMatchedItemCount,
  );
});

test("stars a new matching article through a bookmark rule", async ({
  page,
  api,
  feedServer,
  seedFeed,
}) => {
  const { feed } = await seedFeed({
    fixture: rulesFeed,
    name: "Rules Fixture",
  });
  await seedRule(api, {
    feedId: feed.id,
    mode: "match",
    pattern: sponsoredPattern,
    action: "bookmark",
  });

  await publishUpdatedRulesFeed(api, feedServer, feed.id);
  await page.goto("/starred");

  const main = page.getByRole("main");
  await expect(
    main.getByRole("heading", { name: refreshedRulesFeed.newMatchedItemTitle }),
  ).toBeVisible();
  await expect(
    main.getByRole("heading", { name: refreshedRulesFeed.newOtherItemTitle }),
  ).toHaveCount(0);
  // Existing matching articles were stored before the rule existed, so they
  // are not starred; only the article pulled under the rule is.
  await expect(
    main.getByRole("heading", { name: sponsoredItemTitle }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("button", {
      name: `Starred ${refreshedRulesFeed.newMatchedItemCount}`,
      exact: true,
    }),
  ).toBeVisible();
});

test('confirms before applying a "does not match" rule to existing articles', async ({
  page,
  seedFeed,
}) => {
  const matchedCount = rulesFeed.itemCount - rulesFeed.matchedItemCount;
  const { feed } = await seedFeed({
    fixture: rulesFeed,
    name: "Rules Fixture",
  });
  await page.goto(`/rules?scope=feed:${feed.id}`);

  const main = page.getByRole("main");
  await expect(
    main.getByRole("button", { name: "Scope" }),
  ).toContainText("Rules Fixture");
  await main.getByRole("tab", { name: "Does not match" }).click();
  await main.getByRole("textbox", { name: "Title" }).fill(sponsoredPattern);
  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(
    main.getByRole("tab", { name: `Matched ${matchedCount}` }),
  ).toBeVisible();

  const applySwitch = main.getByRole("switch", {
    name: /Also apply to existing articles/,
  });
  await expect(applySwitch).toBeEnabled();
  await applySwitch.click();
  await expect(
    main.getByRole("switch", {
      name: `Also apply to existing articles (mark ${matchedCount} as read)`,
    }),
  ).toBeChecked();

  // A "does not match" rule can cover most of a feed, so saving with apply asks
  // first and spells out how many articles the bulk change will touch.
  await main.getByRole("button", { name: "Save" }).click();
  const confirm = page.getByRole("dialog", {
    name: "Apply to existing articles?",
  });
  await expect(confirm).toBeVisible();
  await expect(
    confirm.getByText(
      `This will mark ${matchedCount} articles as read at once and cannot be undone.`,
    ),
  ).toBeVisible();
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toBeHidden();

  // Cancelling keeps the editor open without saving or applying anything.
  const sidebar = page.getByRole("complementary");
  await expect(
    sidebar.getByRole("button", {
      name: `Unread ${rulesFeed.itemCount}`,
      exact: true,
    }),
  ).toBeVisible();
  await expect(main.getByText("Rules: 0")).toBeVisible();

  await main.getByRole("button", { name: "Save" }).click();
  const confirmAgain = page.getByRole("dialog", {
    name: "Apply to existing articles?",
  });
  await confirmAgain.getByRole("button", { name: "Apply and save" }).click();
  await expect(confirmAgain).toBeHidden();

  await expect(
    sidebar.getByRole("button", {
      name: `Unread ${rulesFeed.matchedItemCount}`,
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    sidebar.getByRole("button", {
      name: `Rules Fixture ${rulesFeed.matchedItemCount}`,
      exact: true,
    }),
  ).toBeVisible();
  await expect(main.getByText("Rules: 1")).toBeVisible();
});

test("shows an invalid pattern inline after a dry run and after a save attempt", async ({
  page,
  seedFeed,
}) => {
  const { feed } = await seedFeed({
    fixture: rulesFeed,
    name: "Rules Fixture",
  });
  await page.goto(`/rules?scope=feed:${feed.id}`);

  const main = page.getByRole("main");
  await expect(
    main.getByRole("button", { name: "Scope" }),
  ).toContainText("Rules Fixture");
  const patternInput = main.getByRole("textbox", { name: "Title" });
  const save = main.getByRole("button", { name: "Save" });

  await patternInput.fill(sponsoredPattern);
  // Before the first run the preview explains that it is manual.
  await expect(
    main.getByText(
      "Run a dry run to check this rule against every stored article in scope. Pressing Enter in the title field runs it too.",
    ),
  ).toBeVisible();

  await patternInput.fill("(sponsored");
  // Saving no longer waits for a dry run, so the button stays enabled and the
  // backend is the validator.
  await expect(save).toBeEnabled();

  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(main.getByText("Invalid regular expression")).toBeVisible();
  await expect(
    main.getByText("Fix the pattern to run a dry run."),
  ).toBeVisible();
  await expect(patternInput).toHaveAttribute("aria-invalid", "true");

  // A failed save shows the same inline detail instead of only a generic toast.
  await save.click();
  await expect(main.getByText("Invalid regular expression")).toBeVisible();
  await expect(patternInput).toHaveAttribute("aria-invalid", "true");
  await expect(save).toBeEnabled();
});

test("marks results stale after an edit and gates applying until the rule is run again", async ({
  page,
  seedFeed,
}) => {
  const { feed } = await seedFeed({
    fixture: rulesFeed,
    name: "Rules Fixture",
  });
  await page.goto(`/rules?scope=feed:${feed.id}`);

  const main = page.getByRole("main");
  const patternInput = main.getByRole("textbox", { name: "Title" });
  const applySwitch = main.getByRole("switch", {
    name: /Also apply to existing articles/,
  });

  await expect(applySwitch).toBeDisabled();
  await patternInput.fill(sponsoredPattern);
  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(
    main.getByRole("tab", { name: `Matched ${rulesFeed.matchedItemCount}` }),
  ).toBeVisible();

  // A current result offers "Run again" and unlocks applying.
  await expect(main.getByRole("button", { name: "Run again" })).toBeVisible();
  await expect(applySwitch).toBeEnabled();
  await applySwitch.click();
  await expect(applySwitch).toBeChecked();

  // Editing the rule keeps the old results visible but marks them stale, and
  // the irreversible apply option is locked again.
  await patternInput.fill(`${sponsoredPattern}|rules`);
  await expect(
    main.getByText(
      "The rule changed after this dry run. These results are for the previous version; run it again to update them.",
    ),
  ).toBeVisible();
  await expect(main.getByText(sponsoredItemTitle)).toBeVisible();
  await expect(main.getByRole("button", { name: "Dry run" })).toBeVisible();
  await expect(applySwitch).toBeDisabled();

  await main.getByRole("button", { name: "Dry run" }).click();
  await expect(
    main.getByText(
      "The rule changed after this dry run. These results are for the previous version; run it again to update them.",
    ),
  ).toBeHidden();
  await expect(main.getByRole("button", { name: "Run again" })).toBeVisible();
  await expect(applySwitch).toBeEnabled();
});
