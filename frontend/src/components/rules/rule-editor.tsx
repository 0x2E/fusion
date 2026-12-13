import { useEffect, useMemo, useState } from "react";
import {
  ArrowLeft,
  Loader2,
  Play,
  RotateCw,
  Trash2,
  TriangleAlert,
} from "lucide-react";
import type {
  FilterRule,
  FilterRuleAction,
  FilterRulePreview,
  RuleRequest,
} from "@/lib/api";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { useI18n } from "@/lib/i18n";
import {
  emptyRuleDraft,
  getPatternErrorDetail,
  getRuleImpact,
  ruleDraftFromRule,
  ruleDraftToRequest,
  ruleRequestsEqual,
  type RuleDraft,
  type RuleSaveResult,
  type RuleScope,
  type RuleScopeEntry,
} from "@/lib/rules";
import { useDryRunRule } from "@/queries/rules";
import { ruleActionMeta, ruleActions, ruleApplyMeta } from "./rule-action-meta";
import { RuleScopePicker } from "./rule-scope-picker";
import {
  RulePreviewPanel,
  type PreviewStatus,
} from "./rule-preview-panel";

const RISKY_CHANGE_THRESHOLD = 50;

interface DryRunResult {
  request: RuleRequest;
  preview: FilterRulePreview;
}

interface DryRunFailure {
  request: RuleRequest;
  error: unknown;
}

interface RuleEditorProps {
  rule: FilterRule | null;
  initialScope: RuleScope;
  scopeEntries: RuleScopeEntry[];
  scopeLabel: (scope: RuleScope) => string;
  getFeedName: (feedId: number) => string;
  onDirtyChange: (dirty: boolean) => void;
  isSaving: boolean;
  onSave: (
    draft: RuleDraft,
    applyToExisting: boolean,
  ) => Promise<RuleSaveResult>;
  onDelete: (id: number) => Promise<void>;
  onCancel: () => void;
  onBack: () => void;
}

export function RuleEditor({
  rule,
  initialScope,
  scopeEntries,
  scopeLabel,
  getFeedName,
  onDirtyChange,
  isSaving,
  onSave,
  onDelete,
  onCancel,
  onBack,
}: RuleEditorProps) {
  const { t } = useI18n();
  const isNew = rule === null;

  // The editor is remounted when the selection changes, so this baseline only
  // moves on save/cancel (both remount through the parent's key).
  const [baseline] = useState<RuleDraft>(() =>
    rule ? ruleDraftFromRule(rule) : emptyRuleDraft(initialScope),
  );
  const [draft, setDraft] = useState<RuleDraft>(baseline);
  const [apply, setApply] = useState(false);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [isDeleteOpen, setIsDeleteOpen] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const [isApplyConfirmOpen, setIsApplyConfirmOpen] = useState(false);

  const dirty = !ruleRequestsEqual(
    ruleDraftToRequest(draft),
    ruleDraftToRequest(baseline),
  );
  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);

  const request = useMemo(() => ruleDraftToRequest(draft), [draft]);
  const hasPattern = request.pattern.trim() !== "";

  // Results stay tied to the request that produced them. A dry run replaces
  // them only when it succeeds, so the previous page stays visible (dimmed)
  // while a scan is in flight or after it fails.
  const [dryRunResult, setDryRunResult] = useState<DryRunResult | null>(null);
  const [dryRunFailure, setDryRunFailure] =
    useState<DryRunFailure | null>(null);
  const [saveFailure, setSaveFailure] = useState<{
    pattern: string;
    error: unknown;
  } | null>(null);
  const dryRun = useDryRunRule();
  const running = dryRun.isPending;

  const stale =
    dryRunResult !== null &&
    !ruleRequestsEqual(dryRunResult.request, request);

  // Only an error for the pattern as it is now belongs under the field. A 400
  // can also mean "feed not found" or "group not found"; those stay in the
  // preview area or in a toast.
  const dryRunPatternError =
    dryRunFailure === null ||
    dryRunFailure.request.pattern !== request.pattern
      ? null
      : getPatternErrorDetail(dryRunFailure.error);
  const savePatternError =
    saveFailure === null || saveFailure.pattern !== request.pattern
      ? null
      : getPatternErrorDetail(saveFailure.error);
  const invalidPatternDetail = dryRunPatternError ?? savePatternError;

  const previewError =
    dryRunFailure !== null &&
    dryRunPatternError === null &&
    ruleRequestsEqual(dryRunFailure.request, request)
      ? dryRunFailure.error
      : null;

  let status: PreviewStatus;
  if (!hasPattern) {
    status = "prompt";
  } else if (running && dryRunResult === null) {
    status = "loading";
  } else if (dryRunResult !== null) {
    status = "ready";
  } else if (invalidPatternDetail !== null) {
    status = "invalid";
  } else if (previewError !== null) {
    status = "error";
  } else {
    status = "idle";
  }

  // Saving is independent of the dry run: the backend validates the pattern.
  const canSave = hasPattern && !isSaving && !isSubmitting;

  const resultCurrent =
    dryRunResult !== null && !stale && !running && previewError === null;
  const impact =
    resultCurrent && dryRunResult !== null
      ? getRuleImpact(dryRunResult.request.action, dryRunResult.preview)
      : null;
  const changed = dryRunResult?.preview.changed ?? 0;
  const applyAction = draft.action === "drop" ? null : draft.action;
  const applyMeta = applyAction === null ? null : ruleApplyMeta[applyAction];
  const applyAvailable = applyMeta !== null;
  // Applying is irreversible, so it needs a dry run of exactly this rule.
  const applyDisabled = !resultCurrent || changed === 0;
  const applyActive = apply && applyAvailable && !applyDisabled;
  const isRisky =
    applyActive &&
    dryRunResult !== null &&
    (changed > RISKY_CHANGE_THRESHOLD ||
      (draft.mode === "not_match" && changed > 0));
  const actionMeta = ruleActionMeta[draft.action];
  const applyWarning =
    applyMeta === null ? null : t(applyMeta.warningKey, { count: changed });

  const runDryRun = async () => {
    if (!hasPattern || running) return;
    const snapshot = request;
    setDryRunFailure(null);
    try {
      const preview = await dryRun.mutateAsync(snapshot);
      setDryRunResult({ request: snapshot, preview });
    } catch (error) {
      setDryRunFailure({ request: snapshot, error });
    }
  };

  const dryRunLabel = running
    ? t("rules.preview.running")
    : resultCurrent
      ? t("rules.preview.runAgain")
      : t("rules.preview.dryRun");

  const dryRunButton = (
    <Button
      variant="outline"
      size="sm"
      className="shrink-0"
      onClick={() => void runDryRun()}
      disabled={!hasPattern || running}
      aria-label={dryRunLabel}
    >
      {running ? (
        <Loader2 aria-hidden="true" className="animate-spin" />
      ) : resultCurrent ? (
        <RotateCw aria-hidden="true" />
      ) : (
        <Play aria-hidden="true" />
      )}
      <span className="hidden sm:inline">{dryRunLabel}</span>
    </Button>
  );

  // A re-run disables the switch while it scans but keeps the user's choice,
  // so a successful re-run of the same rule does not silently turn applying
  // off. Stale or missing results still reset it.
  useEffect(() => {
    if (!applyAvailable || (applyDisabled && !running)) setApply(false);
  }, [applyAvailable, applyDisabled, running]);

  const modeItems = [
    { value: "match", label: t("rules.mode.match") },
    { value: "not_match", label: t("rules.mode.not_match") },
  ] as const;

  const handleSave = async () => {
    if (!canSave) return;
    const snapshot = request;
    setIsSubmitting(true);
    try {
      const result = await onSave(draft, applyActive);
      if (!result.ok) {
        setSaveFailure({ pattern: snapshot.pattern, error: result.error });
      }
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleDelete = async () => {
    if (rule === null) return;
    setIsDeleting(true);
    try {
      await onDelete(rule.id);
    } finally {
      setIsDeleting(false);
    }
  };

  const handleSaveClick = () => {
    if (isRisky) {
      setIsApplyConfirmOpen(true);
      return;
    }
    void handleSave();
  };

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="space-y-4 border-b border-border px-4 py-4 sm:px-6">
        <div className="flex items-center gap-2">
          <Button
            variant="ghost"
            size="icon-sm"
            className="md:hidden"
            onClick={onBack}
            disabled={isSaving || isSubmitting}
            aria-label={t("rules.back")}
          >
            <ArrowLeft />
          </Button>
          <h2 className="text-base font-semibold">
            {isNew ? t("rules.editor.new") : t("rules.editor.edit")}
          </h2>
        </div>

        <div className="grid gap-y-1.5 md:grid-cols-[max-content_minmax(0,1fr)] md:gap-x-4 md:gap-y-4">
          <label
            id="rule-scope-label"
            className="text-[13px] font-medium md:pt-2.5"
          >
            {t("rules.scope.label")}
          </label>
          <div className="max-w-md">
            <RuleScopePicker
              value={draft.scope}
              label={scopeLabel(draft.scope)}
              entries={scopeEntries}
              labelledBy="rule-scope-label"
              onChange={(scope) =>
                setDraft((current) => ({ ...current, scope }))
              }
            />
          </div>

          <label
            htmlFor="rule-pattern"
            className="mt-2.5 text-[13px] font-medium md:mt-0 md:pt-2.5"
          >
            {t("rules.title.label")}
          </label>
          <div className="min-w-0 space-y-2">
            <Tabs
              value={draft.mode}
              onValueChange={(value) =>
                setDraft((current) => ({
                  ...current,
                  mode: value as RuleDraft["mode"],
                }))
              }
            >
              <TabsList aria-label={t("rules.editor.modeLabel")}>
                {modeItems.map((item) => (
                  <TabsTrigger
                    key={item.value}
                    value={item.value}
                    className="px-3"
                  >
                    {item.label}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
            <Textarea
              id="rule-pattern"
              rows={1}
              value={draft.pattern}
              // A pattern is one line: Enter must not insert a newline, but
              // long patterns wrap so the whole expression stays visible.
              onKeyDown={(event) => {
                // Enter also confirms an IME composition; that must not start
                // a scan while the user is still typing the pattern. Safari
                // reports the confirming Enter after compositionend with
                // isComposing false, hence the keyCode 229 fallback.
                if (
                  event.key !== "Enter" ||
                  event.nativeEvent.isComposing ||
                  event.nativeEvent.keyCode === 229
                ) {
                  return;
                }
                event.preventDefault();
                void runDryRun();
              }}
              onChange={(event) =>
                setDraft((current) => ({
                  ...current,
                  pattern: event.target.value.replace(/[\r\n]/g, ""),
                }))
              }
              placeholder={t("rules.editor.patternPlaceholder")}
              className="min-h-10 resize-none font-mono break-all"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={invalidPatternDetail !== null}
            />
            {invalidPatternDetail !== null ? (
              <div className="space-y-1">
                <p className="text-xs font-medium text-destructive">
                  {t("rules.editor.invalidPattern")}
                </p>
                {invalidPatternDetail !== "" && (
                  <p className="break-words font-mono text-xs text-muted-foreground">
                    {invalidPatternDetail}
                  </p>
                )}
              </div>
            ) : (
              <p className="text-xs text-muted-foreground">
                {t("rules.editor.patternHint")}
              </p>
            )}
          </div>

          <p className="mt-2.5 text-[13px] font-medium md:mt-0 md:pt-2.5">
            {t("rules.action.label")}
          </p>
          <div className="space-y-1.5">
            <Tabs
              value={draft.action}
              aria-label={t("rules.action.label")}
              onValueChange={(value) =>
                setDraft((current) => ({
                  ...current,
                  action: value as FilterRuleAction,
                }))
              }
            >
              <TabsList>
                {ruleActions.map((action) => {
                  const meta = ruleActionMeta[action];
                  const Icon = meta.icon;
                  return (
                    <TabsTrigger key={action} value={action} className="px-3">
                      <Icon aria-hidden="true" />
                      {t(meta.labelKey)}
                    </TabsTrigger>
                  );
                })}
              </TabsList>
            </Tabs>
            <p className="text-[13px] text-muted-foreground">
              {t(actionMeta.descriptionKey)}
            </p>
          </div>
        </div>
      </div>

      <RulePreviewPanel
        pattern={dryRunResult?.request.pattern ?? ""}
        preview={dryRunResult?.preview}
        status={status}
        stale={stale && status === "ready"}
        dim={stale || running}
        headerAction={dryRunButton}
        errorMessage={
          previewError instanceof Error ? previewError.message : undefined
        }
        onRetry={() => void runDryRun()}
        getFeedName={getFeedName}
      />

      <div className="flex flex-col gap-3 border-t border-border bg-muted/30 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-6">
        <div className="min-w-0 space-y-1 sm:flex-1">
          {impact !== null && (
            <p className="text-[13px]">
              {t(impact.sentenceKey, impact.params)}
              {impact.alreadyHandled > 0 &&
                impact.alreadyHandledKey !== null && (
                  <> {t(impact.alreadyHandledKey, { count: impact.alreadyHandled })}</>
                )}
            </p>
          )}
          {applyAvailable && applyMeta !== null && (
            <label
              htmlFor="rule-apply"
              className="flex items-center gap-2.5 text-[13px]"
            >
              <Switch
                id="rule-apply"
                checked={apply}
                onCheckedChange={setApply}
                disabled={applyDisabled}
              />
              <span>
                {resultCurrent
                  ? t(applyMeta.applyLabelKey, { count: changed })
                  : t("rules.apply.needsDryRun")}
              </span>
            </label>
          )}
          {isRisky && applyMeta !== null && (
            <p className="flex items-start gap-1.5 text-[13px] text-amber-600 dark:text-amber-400">
              <TriangleAlert className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              {t(applyMeta.warningKey, { count: changed })}
            </p>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 sm:ml-auto sm:shrink-0">
          {isNew ? (
            <Button
              variant="outline"
              size="sm"
              onClick={onCancel}
              disabled={isSaving || isSubmitting}
            >
              {t("common.cancel")}
            </Button>
          ) : (
            <Button
              variant="ghost"
              size="sm"
              className="text-destructive hover:bg-destructive/10 hover:text-destructive"
              onClick={() => setIsDeleteOpen(true)}
              disabled={isSaving || isSubmitting}
            >
              <Trash2 className="h-4 w-4" />
              {t("common.delete")}
            </Button>
          )}
          <Button size="sm" disabled={!canSave} onClick={handleSaveClick}>
            {isSaving || isSubmitting
              ? t("rules.saving")
              : t("common.save")}
          </Button>
        </div>
      </div>

      <Dialog open={isApplyConfirmOpen} onOpenChange={setIsApplyConfirmOpen}>
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t("rules.applyConfirm.title")}</DialogTitle>
            <DialogDescription>{applyWarning}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setIsApplyConfirmOpen(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              onClick={() => {
                setIsApplyConfirmOpen(false);
                void handleSave();
              }}
            >
              {t("rules.applyConfirm.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={isDeleteOpen} onOpenChange={setIsDeleteOpen}>
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t("rules.deleteConfirm.title")}</DialogTitle>
            <DialogDescription>
              {t("rules.deleteConfirm.description", {
                pattern: rule?.pattern ?? "",
              })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setIsDeleteOpen(false)}
              disabled={isDeleting}
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={() => void handleDelete()}
              disabled={isDeleting}
            >
              {isDeleting ? t("common.deleting") : t("common.delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
