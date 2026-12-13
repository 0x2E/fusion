import { useState } from "react";
import { ChevronDown, Folder, Layers, Rss } from "lucide-react";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover";
import { useI18n } from "@/lib/i18n";
import {
  filterScopeEntries,
  formatRuleScope,
  type RuleScope,
  type RuleScopeEntry,
} from "@/lib/rules";
import { cn } from "@/lib/utils";

interface RuleScopePickerProps {
  value: RuleScope;
  label: string;
  entries: RuleScopeEntry[];
  labelledBy: string;
  onChange: (scope: RuleScope) => void;
}

function ScopeIcon({
  kind,
  className,
}: {
  kind: RuleScope["kind"];
  className?: string;
}) {
  const Icon = kind === "all" ? Layers : kind === "group" ? Folder : Rss;
  return (
    <Icon
      aria-hidden="true"
      className={cn("h-4 w-4 shrink-0 text-muted-foreground", className)}
    />
  );
}

const sections = [
  { kind: "all", headingKey: null },
  { kind: "group", headingKey: "rules.scope.groups" },
  { kind: "feed", headingKey: "rules.scope.feeds" },
] as const;

export function RuleScopePicker({
  value,
  label,
  entries,
  labelledBy,
  onChange,
}: RuleScopePickerProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const selectedValue = formatRuleScope(value);
  // A rule can point at a feed or group that no longer exists (a stale deep
  // link). Keep it in the list so the trigger label and the check mark agree.
  const options = entries.some(
    (entry) => formatRuleScope(entry.scope) === selectedValue,
  )
    ? entries
    : [{ scope: value, label }, ...entries];
  const visible = filterScopeEntries(options, query);

  // Every way of closing (Escape, outside click, picking an entry) goes
  // through here so the next open starts with an empty search.
  const setPickerOpen = (next: boolean) => {
    setOpen(next);
    if (!next) setQuery("");
  };

  return (
    <Popover open={open} onOpenChange={setPickerOpen}>
      <PopoverTrigger
        aria-labelledby={labelledBy}
        className="flex h-10 w-full min-w-0 items-center gap-2 rounded-md border border-input bg-transparent px-3 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 dark:bg-input/30"
      >
        <ScopeIcon kind={value.kind} />
        <span className="min-w-0 flex-1 truncate text-left">{label}</span>
        <ChevronDown
          aria-hidden="true"
          className="h-4 w-4 shrink-0 text-muted-foreground"
        />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-(--anchor-width) min-w-80 gap-0 p-0"
      >
        <PopoverTitle className="sr-only">
          {t("rules.scope.label")}
        </PopoverTitle>
        <Command shouldFilter={false} label={t("rules.scope.search")}>
          <CommandInput
            placeholder={t("rules.scope.search")}
            aria-label={t("rules.scope.search")}
            value={query}
            onValueChange={setQuery}
          />
          <CommandList className="max-h-80">
            <CommandEmpty>{t("rules.scope.empty")}</CommandEmpty>
            {sections.map((section) => {
              const matches = visible.filter(
                (entry) => entry.scope.kind === section.kind,
              );
              if (matches.length === 0) return null;

              return (
                <CommandGroup
                  key={section.kind}
                  heading={
                    section.headingKey === null
                      ? undefined
                      : t(section.headingKey)
                  }
                >
                  {matches.map((entry) => {
                    const entryValue = formatRuleScope(entry.scope);
                    return (
                      <CommandItem
                        key={entryValue}
                        value={entryValue}
                        data-checked={entryValue === selectedValue}
                        onSelect={() => {
                          onChange(entry.scope);
                          setPickerOpen(false);
                        }}
                      >
                        <ScopeIcon kind={entry.scope.kind} />
                        <span className="min-w-0 flex-1 truncate">
                          {entry.label}
                        </span>
                        {entry.hint !== undefined && entry.hint !== "" && (
                          <span className="max-w-[40%] truncate text-xs text-muted-foreground">
                            {entry.hint}
                          </span>
                        )}
                      </CommandItem>
                    );
                  })}
                </CommandGroup>
              );
            })}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
