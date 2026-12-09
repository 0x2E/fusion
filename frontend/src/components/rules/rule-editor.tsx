import { useEffect, useMemo, useState } from "react";
import { ArrowLeft, Trash2, TriangleAlert } from "lucide-react";
import { APIError, type FilterRule, type FilterRuleAction } from "@/lib/api";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { useI18n } from "@/lib/i18n";
import {
  emptyRuleDraft,
  formatRuleScope,
  getRuleImpact,
  getPatternValidationDetail,
  parseRuleScope,
  ruleDraftFromRule,
  ruleDraftToRequest,
  ruleRequestsEqual,
  type RuleDraft,
  type RuleScope,
} from "@/lib/rules";
import { useRulePreview } from "@/queries/rules";
import { ruleActionMeta, ruleActions, ruleApplyMeta } from "./rule-action-meta";
import {
  RulePreviewPanel,
  type PreviewStatus,
} from "./rule-preview-panel";

const PREVIEW_DEBOUNCE_MS = 300;
const RISKY_CHANGE_THRESHOLD = 50;

interface ScopeOption {
  value: string;
  label: string;
}

interface RuleEditorProps {
  rule: FilterRule | null;
  initialScope: RuleScope;
  scopeOptions: ScopeOption[];
  scopeLabel: (scope: RuleScope) => string;
  getFeedName: (feedId: number) => string;
  onDirtyChange: (dirty: boolean) => void;
  isSaving: boolean;
  onSave: (draft: RuleDraft, applyToExisting: boolean) => Promise<boolean>;
  onDelete: (id: number) => Promise<void>;
  onCancel: () => void;
  onBack: () => void;
}

export function RuleEditor({
  rule,
  initialScope,
  scopeOptions,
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
  const debouncedRequest = useDebouncedValue(request, PREVIEW_DEBOUNCE_MS);
  const isDebouncing = !ruleRequestsEqual(request, debouncedRequest);
  const hasPattern = request.pattern.trim() !== "";
  const preview = useRulePreview(
    debouncedRequest,
    hasPattern && !isDebouncing,
  );

  // A 400 can also mean "feed not found" or "group not found"; only pattern
  // errors belong next to the pattern input. Everything else is shown in the
  // preview area.
  const validationError =
    !isDebouncing &&
    preview.error instanceof APIError &&
    preview.error.status === 400
      ? preview.error
      : null;
  const invalidPatternDetail =
    validationError === null
      ? null
      : getPatternValidationDetail(validationError.message);
  const previewError =
    !isDebouncing && preview.error !== null && invalidPatternDetail === null
      ? preview.error
      : null;

  let status: PreviewStatus;
  if (!hasPattern) {
    status = "prompt";
  } else if (invalidPatternDetail !== null) {
    status = "invalid";
  } else if (previewError !== null) {
    status = "error";
  } else if (preview.data !== undefined) {
    status = "ready";
  } else {
    status = "loading";
  }

  const canSave =
    hasPattern &&
    !isDebouncing &&
    !preview.isFetching &&
    preview.data !== undefined &&
    preview.error === null &&
    !isSaving &&
    !isSubmitting;

  const impact =
    status === "ready" && !isDebouncing && preview.data !== undefined
      ? getRuleImpact(debouncedRequest.action, preview.data)
      : null;
  const changed = preview.data?.changed ?? 0;
  const applyAction = draft.action === "drop" ? null : draft.action;
  const applyMeta = applyAction === null ? null : ruleApplyMeta[applyAction];
  const applyAvailable = applyMeta !== null;
  const applyDisabled = preview.data === undefined || changed === 0;
  const applyActive = apply && applyAvailable && !applyDisabled;
  const isRisky =
    applyActive &&
    preview.data !== undefined &&
    (changed > RISKY_CHANGE_THRESHOLD ||
      (draft.mode === "not_match" && changed > 0));
  const actionMeta = ruleActionMeta[draft.action];
  const applyWarning =
    applyMeta === null ? null : t(applyMeta.warningKey, { count: changed });

  useEffect(() => {
    if (!applyAvailable || applyDisabled) setApply(false);
  }, [applyAvailable, applyDisabled]);

  const currentScopeValue = formatRuleScope(draft.scope);
  const selectOptions = scopeOptions.some(
    (option) => option.value === currentScopeValue,
  )
    ? scopeOptions
    : [
        { value: currentScopeValue, label: scopeLabel(draft.scope) },
        ...scopeOptions,
      ];

  const modeItems = [
    { value: "match", label: t("rules.mode.match") },
    { value: "not_match", label: t("rules.mode.not_match") },
  ];

  const handleSave = async () => {
    if (!canSave) return;
    setIsSubmitting(true);
    try {
      await onSave(draft, applyActive);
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

        <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
          <div className="space-y-1.5">
            <label
              id="rule-scope-label"
              className="text-[13px] font-medium"
            >
              {t("rules.scope.label")}
            </label>
            <Select
              items={selectOptions}
              value={currentScopeValue}
              onValueChange={(value) => {
                if (!value) return;
                setDraft((current) => ({
                  ...current,
                  scope: parseRuleScope(value),
                }));
              }}
            >
              <SelectTrigger
                className="h-10 w-full"
                aria-labelledby="rule-scope-label"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {selectOptions.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <label htmlFor="rule-pattern" className="text-[13px] font-medium">
              {t("rules.title.label")}
            </label>
            <div className="flex gap-2">
              <Select
                items={modeItems}
                value={draft.mode}
                onValueChange={(value) => {
                  if (!value) return;
                  setDraft((current) => ({
                    ...current,
                    mode: value as RuleDraft["mode"],
                  }));
                }}
              >
                <SelectTrigger
                  className="h-10 w-44 shrink-0"
                  aria-label={t("rules.editor.modeLabel")}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {modeItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Input
                id="rule-pattern"
                value={draft.pattern}
                onChange={(event) =>
                  setDraft((current) => ({
                    ...current,
                    pattern: event.target.value,
                  }))
                }
                placeholder={t("rules.editor.patternPlaceholder")}
                className="h-10 font-mono"
                autoComplete="off"
                spellCheck={false}
                aria-invalid={invalidPatternDetail !== null}
              />
            </div>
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
        </div>

        <div className="space-y-1.5">
          <p className="text-[13px] font-medium">{t("rules.action.label")}</p>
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

      <RulePreviewPanel
        pattern={debouncedRequest.pattern}
        preview={preview.data}
        status={status}
        updating={isDebouncing || preview.isFetching}
        errorMessage={previewError?.message}
        onRetry={() => {
          void preview.refetch();
        }}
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
                {preview.data === undefined
                  ? t("rules.apply.unknown")
                  : t(applyMeta.applyLabelKey, { count: changed })}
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
