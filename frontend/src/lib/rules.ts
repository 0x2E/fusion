import {
  APIError,
  type FilterRule,
  type FilterRuleAction,
  type FilterRuleMode,
  type FilterRulePreview,
  type RuleRequest,
} from "@/lib/api";
import type { TranslationKey } from "@/lib/i18n";

export type RuleScope =
  | { kind: "all" }
  | { kind: "feed"; id: number }
  | { kind: "group"; id: number };

const scopeValuePattern = /^(feed|group):([1-9]\d*)$/;

// Search params are user-editable, so anything malformed falls back to the
// widest scope instead of creating a rule for a feed that cannot exist.
export function parseRuleScope(value: string | null | undefined): RuleScope {
  if (!value) return { kind: "all" };

  const match = scopeValuePattern.exec(value);
  if (!match) return { kind: "all" };

  const id = Number(match[2]);
  if (!Number.isSafeInteger(id)) return { kind: "all" };

  return { kind: match[1] as "feed" | "group", id };
}

export function formatRuleScope(scope: RuleScope): string {
  return scope.kind === "all" ? "all" : `${scope.kind}:${scope.id}`;
}

export function scopeFromRule(
  rule: Pick<FilterRule, "feed_id" | "group_id">,
): RuleScope {
  if (rule.feed_id !== null) return { kind: "feed", id: rule.feed_id };
  if (rule.group_id !== null) return { kind: "group", id: rule.group_id };
  return { kind: "all" };
}

export function scopeToRuleFields(scope: RuleScope): {
  feed_id: number | null;
  group_id: number | null;
} {
  return {
    feed_id: scope.kind === "feed" ? scope.id : null,
    group_id: scope.kind === "group" ? scope.id : null,
  };
}

// One selectable row in the scope picker. `hint` is the feed's group name: it
// is shown muted and is part of what search matches.
export interface RuleScopeEntry {
  scope: RuleScope;
  label: string;
  hint?: string;
}

// Deliberately substring-only: cmdk's default fuzzy scoring is too loose for
// picking a subscription ("eng" matched "Design").
export function filterScopeEntries(
  entries: readonly RuleScopeEntry[],
  query: string,
): RuleScopeEntry[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return [...entries];

  return entries.filter(
    (entry) =>
      entry.label.toLowerCase().includes(needle) ||
      (entry.scope.kind === "feed" &&
        entry.hint !== undefined &&
        entry.hint.toLowerCase().includes(needle)),
  );
}

export function ruleRequestsEqual(a: RuleRequest, b: RuleRequest): boolean {
  return (
    (a.feed_id ?? null) === (b.feed_id ?? null) &&
    (a.group_id ?? null) === (b.group_id ?? null) &&
    a.mode === b.mode &&
    a.pattern === b.pattern &&
    a.action === b.action
  );
}

export interface RuleDraft {
  scope: RuleScope;
  mode: FilterRuleMode;
  pattern: string;
  action: FilterRuleAction;
}

export function emptyRuleDraft(scope: RuleScope): RuleDraft {
  return { scope, mode: "match", pattern: "", action: "read" };
}

export function ruleDraftFromRule(rule: FilterRule): RuleDraft {
  return {
    scope: scopeFromRule(rule),
    mode: rule.mode,
    pattern: rule.pattern,
    action: rule.action,
  };
}

export function ruleDraftToRequest(draft: RuleDraft): RuleRequest {
  return {
    ...scopeToRuleFields(draft.scope),
    mode: draft.mode,
    // The backend trims and stores the trimmed pattern. Sending the same form
    // keeps preview counts, highlighting and the saved rule in agreement.
    pattern: draft.pattern.trim(),
    action: draft.action,
  };
}

// Pattern errors are 400s whose message starts with this exact prefix. The
// remainder is the regexp detail, shown as secondary text so users can see
// what the compiler objected to.
const PATTERN_ERROR_PREFIX = "invalid pattern: ";

export function getPatternValidationDetail(message: string): string | null {
  if (!message.startsWith(PATTERN_ERROR_PREFIX)) return null;
  return message.slice(PATTERN_ERROR_PREFIX.length).trim();
}

// Pattern errors are shown inline under the field; every other 400 (unknown
// feed or group, bad mode or action) is not about the pattern.
export function getPatternErrorDetail(error: unknown): string | null {
  if (!(error instanceof APIError) || error.status !== 400) return null;
  return getPatternValidationDetail(error.message);
}

// The page owns create/update/apply; returning the failure lets the editor
// show a pattern error next to the field instead of only as a toast.
export type RuleSaveResult = { ok: true } | { ok: false; error: unknown };

export interface HighlightSegment {
  text: string;
  match: boolean;
}

// Highlighting is best-effort only: RE2 accepts syntax that JavaScript does
// not, and a bad pattern must never break the preview rows.
export function splitHighlight(
  text: string,
  pattern: string,
): HighlightSegment[] {
  const whole = [{ text, match: false }];
  if (!pattern.trim()) return whole;

  let regex: RegExp;
  try {
    regex = new RegExp(pattern, "gi");
  } catch {
    return whole;
  }

  const segments: HighlightSegment[] = [];
  let lastIndex = 0;
  for (const match of text.matchAll(regex)) {
    const value = match[0];
    // Zero-width matches (e.g. \b or a*) would produce invisible marks.
    if (value === "") continue;

    const start = match.index ?? 0;
    if (start > lastIndex) {
      segments.push({ text: text.slice(lastIndex, start), match: false });
    }
    segments.push({ text: value, match: true });
    lastIndex = start + value.length;
  }

  if (segments.length === 0) return whole;
  if (lastIndex < text.length) {
    segments.push({ text: text.slice(lastIndex), match: false });
  }
  return segments;
}

export interface RuleImpact {
  sentenceKey: TranslationKey;
  params: { matched: number; changed: number };
  alreadyHandled: number;
  alreadyHandledKey: TranslationKey | null;
}

// Drop rules never change stored articles, so `changed` is meaningless for
// them even though the backend still sends 0.
export function getRuleImpact(
  action: FilterRuleAction,
  preview: Pick<FilterRulePreview, "matched_total" | "changed">,
): RuleImpact {
  const matched = preview.matched_total;

  if (action === "drop") {
    return {
      sentenceKey: "rules.impact.drop",
      params: { matched, changed: 0 },
      alreadyHandled: 0,
      alreadyHandledKey: null,
    };
  }

  const changed = Math.max(0, Math.min(preview.changed, matched));
  return {
    sentenceKey:
      action === "read" ? "rules.impact.read" : "rules.impact.bookmark",
    params: { matched, changed },
    alreadyHandled: matched - changed,
    alreadyHandledKey:
      action === "read"
        ? "rules.impact.alreadyRead"
        : "rules.impact.alreadyBookmarked",
  };
}
