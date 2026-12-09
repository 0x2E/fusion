import type { FilterRuleAction } from "@/lib/api";
import { Badge } from "@/components/ui/badge";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { ruleActionMeta } from "./rule-action-meta";

export function RuleActionBadge({
  action,
  className,
}: {
  action: FilterRuleAction;
  className?: string;
}) {
  const { t } = useI18n();
  const meta = ruleActionMeta[action];
  const Icon = meta.icon;

  return (
    <Badge
      variant="outline"
      className={cn("gap-1 bg-transparent", meta.badgeClassName, className)}
    >
      <Icon aria-hidden="true" />
      {t(meta.labelKey)}
    </Badge>
  );
}
