import { describe, expect, it } from "vitest";
import { APIError } from "@/lib/api";
import {
  filterScopeEntries,
  formatRuleScope,
  getRuleImpact,
  getPatternErrorDetail,
  getPatternValidationDetail,
  parseRuleScope,
  ruleDraftToRequest,
  ruleRequestsEqual,
  scopeFromRule,
  scopeToRuleFields,
  splitHighlight,
  type RuleScope,
  type RuleScopeEntry,
} from "./rules";

describe("rule scope values", () => {
  it("parses the two scoped forms", () => {
    expect(parseRuleScope("feed:42")).toEqual({ kind: "feed", id: 42 });
    expect(parseRuleScope("group:7")).toEqual({ kind: "group", id: 7 });
  });

  it("treats missing, malformed and unsafe values as all feeds", () => {
    expect(parseRuleScope(undefined)).toEqual({ kind: "all" });
    expect(parseRuleScope("")).toEqual({ kind: "all" });
    expect(parseRuleScope("all")).toEqual({ kind: "all" });
    expect(parseRuleScope("feed:0")).toEqual({ kind: "all" });
    expect(parseRuleScope("feed:-1")).toEqual({ kind: "all" });
    expect(parseRuleScope("feed:1.5")).toEqual({ kind: "all" });
    expect(parseRuleScope("feed:abc")).toEqual({ kind: "all" });
    expect(parseRuleScope("group:1:2")).toEqual({ kind: "all" });
    expect(parseRuleScope("feed:99999999999999999999")).toEqual({
      kind: "all",
    });
  });

  it("round-trips every scope kind", () => {
    const scopes: RuleScope[] = [
      { kind: "all" },
      { kind: "feed", id: 3 },
      { kind: "group", id: 9 },
    ];
    for (const scope of scopes) {
      expect(parseRuleScope(formatRuleScope(scope))).toEqual(scope);
    }
  });

  it("maps rules to one scope and back", () => {
    expect(scopeFromRule({ feed_id: 5, group_id: null })).toEqual({
      kind: "feed",
      id: 5,
    });
    expect(scopeFromRule({ feed_id: null, group_id: 2 })).toEqual({
      kind: "group",
      id: 2,
    });
    expect(scopeFromRule({ feed_id: null, group_id: null })).toEqual({
      kind: "all",
    });

    expect(scopeToRuleFields({ kind: "feed", id: 5 })).toEqual({
      feed_id: 5,
      group_id: null,
    });
    expect(scopeToRuleFields({ kind: "group", id: 2 })).toEqual({
      feed_id: null,
      group_id: 2,
    });
    expect(scopeToRuleFields({ kind: "all" })).toEqual({
      feed_id: null,
      group_id: null,
    });
  });
});

describe("splitHighlight", () => {
  it("splits every case-insensitive match out of the title", () => {
    expect(splitHighlight("Sponsored: Rust and GO", "rust|go")).toEqual([
      { text: "Sponsored: ", match: false },
      { text: "Rust", match: true },
      { text: " and ", match: false },
      { text: "GO", match: true },
    ]);
  });

  it("keeps the whole title when the pattern does not compile in JS", () => {
    expect(splitHighlight("A title", "(?<=a)b")).toEqual([
      { text: "A title", match: false },
    ]);
  });

  it("ignores zero-width matches instead of emitting empty marks", () => {
    expect(splitHighlight("rust", "\\b")).toEqual([
      { text: "rust", match: false },
    ]);
    // a* matches empty strings and the leading "aaa" only.
    expect(splitHighlight("aaa bbb", "a*")).toEqual([
      { text: "aaa", match: true },
      { text: " bbb", match: false },
    ]);
  });

  it("returns the whole title for an empty pattern", () => {
    expect(splitHighlight("A title", "  ")).toEqual([
      { text: "A title", match: false },
    ]);
  });
});

describe("getRuleImpact", () => {
  it("selects copy and counts for mark as read", () => {
    const impact = getRuleImpact("read", { matched_total: 10, changed: 3 });
    expect(impact.sentenceKey).toBe("rules.impact.read");
    expect(impact.params).toEqual({ matched: 10, changed: 3 });
    expect(impact.alreadyHandled).toBe(7);
    expect(impact.alreadyHandledKey).toBe("rules.impact.alreadyRead");
  });

  it("selects copy and counts for bookmark", () => {
    const impact = getRuleImpact("bookmark", {
      matched_total: 10,
      changed: 4,
    });
    expect(impact.sentenceKey).toBe("rules.impact.bookmark");
    expect(impact.params).toEqual({ matched: 10, changed: 4 });
    expect(impact.alreadyHandled).toBe(6);
    expect(impact.alreadyHandledKey).toBe("rules.impact.alreadyBookmarked");
  });

  it("never reports changes for drop rules", () => {
    const impact = getRuleImpact("drop", { matched_total: 10, changed: 10 });
    expect(impact.sentenceKey).toBe("rules.impact.drop");
    expect(impact.params).toEqual({ matched: 10, changed: 0 });
    expect(impact.alreadyHandled).toBe(0);
    expect(impact.alreadyHandledKey).toBeNull();
  });

  it("clamps a bad changed count into the matched range", () => {
    expect(
      getRuleImpact("read", { matched_total: 2, changed: 9 }).params.changed,
    ).toBe(2);
    expect(
      getRuleImpact("read", { matched_total: 2, changed: -1 }).params.changed,
    ).toBe(0);
  });
});

describe("filterScopeEntries", () => {
  const entries: RuleScopeEntry[] = [
    { scope: { kind: "all" }, label: "All feeds" },
    { scope: { kind: "group", id: 1 }, label: "Engineering" },
    {
      scope: { kind: "feed", id: 2 },
      label: "Cloudflare Blog",
      hint: "Engineering",
    },
    {
      scope: { kind: "feed", id: 3 },
      label: "Smashing Magazine",
      hint: "Design",
    },
    { scope: { kind: "feed", id: 4 }, label: "GitHub Blog", hint: "Reading" },
  ];

  it("matches names case-insensitively by substring", () => {
    expect(
      filterScopeEntries(entries, "ENG").map((entry) => entry.label),
    ).toEqual(["Engineering", "Cloudflare Blog"]);
    expect(
      filterScopeEntries(entries, "blog").map((entry) => entry.label),
    ).toEqual(["Cloudflare Blog", "GitHub Blog"]);
  });

  it("matches a feed by its group name", () => {
    expect(
      filterScopeEntries(entries, "design").map((entry) => entry.label),
    ).toEqual(["Smashing Magazine"]);
    // A group's own name works through its label, not through a hint.
    expect(
      filterScopeEntries(entries, "engineering").map(
        (entry) => entry.label,
      ),
    ).toEqual(["Engineering", "Cloudflare Blog"]);
  });

  it("trims the query and keeps everything for an empty one", () => {
    expect(filterScopeEntries(entries, "  ")).toHaveLength(entries.length);
    expect(
      filterScopeEntries(entries, "  cloud  ").map((entry) => entry.label),
    ).toEqual(["Cloudflare Blog"]);
  });

  it("does not use fuzzy scoring", () => {
    // cmdk's default matcher scored "eng" as a hit for "Design"; substring
    // matching keeps that out.
    const labels = filterScopeEntries(entries, "eng").map(
      (entry) => entry.label,
    );
    expect(labels).not.toContain("Smashing Magazine");
    expect(filterScopeEntries(entries, "nothing here")).toEqual([]);
  });
});

describe("ruleDraftToRequest", () => {
  it("converts the scope into exactly one rule id field", () => {
    expect(
      ruleDraftToRequest({
        scope: { kind: "feed", id: 5 },
        mode: "not_match",
        pattern: "  sponsored  ",
        action: "bookmark",
      }),
    ).toEqual({
      feed_id: 5,
      group_id: null,
      mode: "not_match",
      pattern: "sponsored",
      action: "bookmark",
    });
  });

  it("trims the pattern the way the backend stores it", () => {
    expect(
      ruleDraftToRequest({
        scope: { kind: "all" },
        mode: "match",
        pattern: "\t rust \n",
        action: "read",
      }).pattern,
    ).toBe("rust");
  });
});

describe("getPatternValidationDetail", () => {
  it("returns the detail after the exact backend prefix", () => {
    expect(
      getPatternValidationDetail(
        "invalid pattern: error parsing regexp: missing closing ]: `[`",
      ),
    ).toBe("error parsing regexp: missing closing ]: `[`");
  });

  it("allows a prefix with no detail", () => {
    expect(getPatternValidationDetail("invalid pattern: ")).toBe("");
  });

  it("rejects other 400s and loose 'pattern' mentions", () => {
    expect(getPatternValidationDetail("feed not found")).toBeNull();
    expect(getPatternValidationDetail("group not found")).toBeNull();
    expect(getPatternValidationDetail("pattern is required")).toBeNull();
    expect(getPatternValidationDetail("invalid pattern is required")).toBeNull();
  });
});

describe("getPatternErrorDetail", () => {
  it("returns the detail for a 400 pattern error", () => {
    expect(
      getPatternErrorDetail(
        new APIError(400, "invalid pattern: error parsing regexp: missing closing ]: `[`"),
      ),
    ).toBe("error parsing regexp: missing closing ]: `[`");
  });

  it("ignores other statuses and other 400s", () => {
    expect(
      getPatternErrorDetail(new APIError(400, "feed not found")),
    ).toBeNull();
    expect(
      getPatternErrorDetail(new APIError(500, "invalid pattern: boom")),
    ).toBeNull();
    expect(getPatternErrorDetail(new Error("invalid pattern: boom"))).toBeNull();
  });
});

describe("ruleRequestsEqual", () => {
  const base = {
    feed_id: null,
    group_id: null,
    mode: "match" as const,
    pattern: "sponsored",
    action: "read" as const,
  };

  it("treats a missing scope id like null", () => {
    expect(
      ruleRequestsEqual(
        base,
        { mode: "match", pattern: "sponsored", action: "read" },
      ),
    ).toBe(true);
  });

  it("detects every field that changes the preview", () => {
    expect(ruleRequestsEqual(base, { ...base, feed_id: 3 })).toBe(false);
    expect(ruleRequestsEqual(base, { ...base, group_id: 3 })).toBe(false);
    expect(ruleRequestsEqual(base, { ...base, mode: "not_match" })).toBe(false);
    expect(ruleRequestsEqual(base, { ...base, pattern: "sponsor" })).toBe(false);
    expect(ruleRequestsEqual(base, { ...base, action: "drop" })).toBe(false);
  });
});
