import { Ban, CircleCheck, Star, type LucideIcon } from "lucide-react";
import type { FilterRuleAction } from "@/lib/api";
import type { TranslationKey } from "@/lib/i18n";

export interface RuleActionMeta {
  icon: LucideIcon;
  labelKey: TranslationKey;
  descriptionKey: TranslationKey;
  badgeClassName: string;
}

// Apply-only copy exists for the two stored-article actions; drop rules are
// never applied to existing articles, so they deliberately have no entry here.
export interface RuleApplyMeta {
  applyLabelKey: TranslationKey;
  warningKey: TranslationKey;
}

export const ruleApplyMeta: Record<
  Exclude<FilterRuleAction, "drop">,
  RuleApplyMeta
> = {
  read: {
    applyLabelKey: "rules.apply.read",
    warningKey: "rules.apply.warning.read",
  },
  bookmark: {
    applyLabelKey: "rules.apply.bookmark",
    warningKey: "rules.apply.warning.bookmark",
  },
};

// Colours reuse the app's existing meanings: primary for read (same as the
// unread dot and buttons), amber for bookmarks/starred, destructive for the
// one action that discards data.
export const ruleActionMeta: Record<FilterRuleAction, RuleActionMeta> = {
  read: {
    icon: CircleCheck,
    labelKey: "rules.action.read",
    descriptionKey: "rules.action.read.description",
    badgeClassName: "border-primary/50 text-primary",
  },
  bookmark: {
    icon: Star,
    labelKey: "rules.action.bookmark",
    descriptionKey: "rules.action.bookmark.description",
    badgeClassName:
      "border-amber-500/60 text-amber-600 dark:text-amber-500",
  },
  drop: {
    icon: Ban,
    labelKey: "rules.action.drop",
    descriptionKey: "rules.action.drop.description",
    badgeClassName: "border-destructive/50 text-destructive",
  },
};

export const ruleActions: FilterRuleAction[] = ["read", "bookmark", "drop"];
