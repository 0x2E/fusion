import { ListFilter, Plus } from "lucide-react";
import type { FilterRule } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { scopeFromRule, type RuleScope } from "@/lib/rules";
import { RuleActionBadge } from "./rule-action-badge";

interface RuleListProps {
  rules: FilterRule[];
  isLoading: boolean;
  isError: boolean;
  onRetry: () => void;
  selectedRuleId: number | null;
  newScope: RuleScope | null;
  scopeLabel: (scope: RuleScope) => string;
  onSelectRule: (rule: FilterRule) => void;
  onNewRule: () => void;
  onResumeNewRule: () => void;
  disabled: boolean;
  mobileHidden: boolean;
}

export function RuleList({
  rules,
  isLoading,
  isError,
  onRetry,
  selectedRuleId,
  newScope,
  scopeLabel,
  onSelectRule,
  onNewRule,
  onResumeNewRule,
  disabled,
  mobileHidden,
}: RuleListProps) {
  const { t } = useI18n();

  return (
    <div
      className={cn(
        "min-h-0 w-full shrink-0 overflow-y-auto border-r border-border md:block md:w-[340px] lg:w-[380px]",
        mobileHidden && "hidden md:block",
      )}
    >
      <p className="px-4 pb-2 pt-4 text-[13px] text-muted-foreground sm:px-6 md:px-4">
        {t("rules.list.intro")}
      </p>

      {isLoading && (
        <p className="px-4 py-10 text-center text-sm text-muted-foreground">
          {t("rules.loading")}
        </p>
      )}

      {isError && !isLoading && (
        <div className="flex flex-col items-center gap-3 px-4 py-10 text-center">
          <p className="text-sm text-destructive">{t("rules.list.loadError")}</p>
          <Button variant="outline" size="sm" onClick={onRetry}>
            {t("rules.retry")}
          </Button>
        </div>
      )}

      {!isLoading && !isError && (
        <ul className="space-y-0.5 px-2 pb-4">
          {newScope && (
            <li>
              <button
                type="button"
                onClick={onResumeNewRule}
                disabled={disabled}
                aria-current="true"
                className="w-full rounded-lg border border-dashed border-foreground/30 bg-accent/40 px-3 py-2.5 text-left text-sm hover:bg-accent/60 disabled:pointer-events-none disabled:opacity-50"
              >
                <span className="flex items-center gap-1.5">
                  <Plus className="h-3.5 w-3.5 text-muted-foreground" />
                  {t("rules.list.newItem", { scope: scopeLabel(newScope) })}
                </span>
              </button>
            </li>
          )}

          {rules.map((rule) => {
            const scope = scopeFromRule(rule);

            return (
              <li key={rule.id}>
                <button
                  type="button"
                  onClick={() => onSelectRule(rule)}
                  disabled={disabled}
                  aria-current={
                    !newScope && selectedRuleId === rule.id ? "true" : undefined
                  }
                  className={cn(
                    "flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-left transition-colors",
                    !newScope && selectedRuleId === rule.id
                      ? "bg-accent"
                      : "hover:bg-accent/50",
                    disabled && "pointer-events-none opacity-50",
                  )}
                >
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-1.5 text-sm">
                      <span className="shrink-0 text-muted-foreground">
                        {rule.mode === "not_match"
                          ? t("rules.mode.not_match")
                          : t("rules.mode.match")}
                      </span>
                      <code className="min-w-0 truncate font-mono text-[13px]">
                        {rule.pattern}
                      </code>
                    </span>
                    <span className="mt-1 block truncate text-[13px] text-muted-foreground">
                      {scopeLabel(scope)}
                    </span>
                  </span>
                  <RuleActionBadge action={rule.action} />
                </button>
              </li>
            );
          })}

          {rules.length === 0 && !newScope && (
            <li className="flex flex-col items-center gap-2 px-3 py-10 text-center text-sm text-muted-foreground">
              <ListFilter className="h-5 w-5" />
              <span>{t("rules.list.empty")}</span>
              <Button
                variant="outline"
                size="sm"
                onClick={onNewRule}
                disabled={disabled}
              >
                {t("rules.new")}
              </Button>
            </li>
          )}
        </ul>
      )}
    </div>
  );
}
