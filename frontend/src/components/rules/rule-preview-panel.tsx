import { useState } from "react";
import type { FilterRulePreview } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useI18n } from "@/lib/i18n";
import { splitHighlight } from "@/lib/rules";
import { cn, formatDate } from "@/lib/utils";

type PreviewView = "matched" | "unmatched";
export type PreviewStatus =
  | "prompt"
  | "idle"
  | "invalid"
  | "error"
  | "loading"
  | "ready";

interface RulePreviewPanelProps {
  pattern: string;
  preview: FilterRulePreview | undefined;
  status: PreviewStatus;
  // Results stay visible under a note while they describe an older draft.
  stale?: boolean;
  // Dimmed while stale or while their replacement is being scanned.
  dim?: boolean;
  headerAction?: React.ReactNode;
  errorMessage?: string;
  onRetry: () => void;
  getFeedName: (feedId: number) => string;
}

export function RulePreviewPanel({
  pattern,
  preview,
  status,
  stale = false,
  dim = false,
  headerAction,
  errorMessage,
  onRetry,
  getFeedName,
}: RulePreviewPanelProps) {
  const { t } = useI18n();
  const [view, setView] = useState<PreviewView>("matched");

  const matchedTotal = preview?.matched_total;
  const unmatchedTotal = preview?.unmatched_total;
  const rows =
    preview === undefined
      ? []
      : view === "matched"
        ? preview.matched
        : preview.unmatched;
  const viewTotal = view === "matched" ? matchedTotal : unmatchedTotal;
  // The backend caps each list but counts every item, so a total larger than
  // the rows means the list is truncated.
  const truncated = viewTotal !== undefined && viewTotal > rows.length;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center justify-between gap-2 px-4 py-2 sm:px-6">
        <div className="flex min-w-0 items-center gap-3">
          <span className="shrink-0 text-[13px] font-medium">
            {t("rules.preview.title")}
          </span>
          <Tabs
            value={view}
            aria-label={t("rules.preview.title")}
            onValueChange={(value) => setView(value as PreviewView)}
          >
            <TabsList variant="line">
              <TabsTrigger value="matched" className="text-[13px]">
                {t("rules.preview.matched", {
                  count: matchedTotal ?? "–",
                })}
              </TabsTrigger>
              <TabsTrigger value="unmatched" className="text-[13px]">
                {t("rules.preview.unmatched", {
                  count: unmatchedTotal ?? "–",
                })}
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>
        <div className="flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
          {preview !== undefined && (
            <span className="hidden sm:inline">
              {t("rules.preview.scanned", {
                count: preview.matched_total + preview.unmatched_total,
              })}
            </span>
          )}
          {headerAction}
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto border-t border-border">
        {status === "prompt" && <Message>{t("rules.preview.prompt")}</Message>}
        {status === "idle" && <Message>{t("rules.preview.idle")}</Message>}
        {status === "invalid" && (
          <Message>{t("rules.preview.invalidPattern")}</Message>
        )}
        {status === "ready" && errorMessage !== undefined && (
          <div className="flex items-start justify-between gap-3 border-b border-border px-4 py-2 sm:px-6">
            <p className="text-[13px] text-destructive">{errorMessage}</p>
            <Button variant="outline" size="sm" onClick={onRetry}>
              {t("rules.retry")}
            </Button>
          </div>
        )}
        {stale && (
          <p className="border-b border-border bg-muted/50 px-4 py-2 text-[13px] text-muted-foreground sm:px-6">
            {t("rules.preview.stale")}
          </p>
        )}
        {status === "error" && (
          <Message>
            <p className="text-destructive">
              {errorMessage ?? t("rules.preview.error")}
            </p>
            <Button variant="outline" size="sm" onClick={onRetry}>
              {t("rules.retry")}
            </Button>
          </Message>
        )}
        {status === "loading" && <Message>{t("rules.preview.loading")}</Message>}
        {status === "ready" && rows.length === 0 && (
          <Message>
            {view === "matched"
              ? t("rules.preview.noMatched")
              : t("rules.preview.noUnmatched")}
          </Message>
        )}
        {status === "ready" && rows.length > 0 && (
          <ul
            className={cn(
              "divide-y divide-border transition-opacity",
              dim && "opacity-50",
            )}
          >
            {rows.map((item) => (
              <li
                key={item.id}
                className="flex items-start gap-3 px-4 py-2 text-sm sm:items-center sm:px-6"
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    "mt-[7px] h-1.5 w-1.5 shrink-0 rounded-full sm:mt-0",
                    item.unread ? "bg-primary" : "bg-transparent",
                  )}
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate">
                    {splitHighlight(item.title, pattern).map((segment, index) =>
                      segment.match ? (
                        <mark
                          key={index}
                          className="rounded-sm bg-foreground/10 px-0.5 font-medium text-foreground"
                        >
                          {segment.text}
                        </mark>
                      ) : (
                        <span key={index}>{segment.text}</span>
                      ),
                    )}
                  </span>
                  <span className="mt-0.5 flex items-center gap-2 text-xs text-muted-foreground sm:hidden">
                    <span className="min-w-0 truncate">
                      {getFeedName(item.feed_id)}
                    </span>
                    <span className="shrink-0 whitespace-nowrap">
                      {formatDate(item.pub_date)}
                    </span>
                  </span>
                </span>
                <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">
                  {getFeedName(item.feed_id)}
                </span>
                <span className="hidden min-w-20 shrink-0 whitespace-nowrap text-right text-xs text-muted-foreground sm:block">
                  {formatDate(item.pub_date)}
                </span>
              </li>
            ))}
          </ul>
        )}
        {status === "ready" && rows.length > 0 && truncated && (
          <p className="border-t border-border px-4 py-3 text-center text-xs text-muted-foreground sm:px-6">
            {t("rules.preview.truncated", {
              shown: rows.length,
              total: viewTotal,
            })}
          </p>
        )}
      </div>
    </div>
  );
}

function Message({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center text-[13px] text-muted-foreground">
      {children}
    </div>
  );
}
