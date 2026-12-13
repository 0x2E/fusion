import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { ListFilter, Plus } from "lucide-react";
import { getRouteApi, useNavigate } from "@tanstack/react-router";
import { toast } from "sonner";
import { AppLayout } from "@/components/layout/app-layout";
import { ContentHeader } from "@/components/layout/content-header";
import { SidebarTrigger } from "@/components/layout/sidebar-trigger";
import { RuleEditor } from "@/components/rules/rule-editor";
import { RuleList } from "@/components/rules/rule-list";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { FilterRule } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import {
  formatRuleScope,
  getPatternErrorDetail,
  parseRuleScope,
  ruleDraftToRequest,
  type RuleDraft,
  type RuleSaveResult,
  type RuleScope,
  type RuleScopeEntry,
} from "@/lib/rules";
import { cn } from "@/lib/utils";
import { useFeedLookup } from "@/queries/feeds";
import { useGroups } from "@/queries/groups";
import {
  useApplyRule,
  useCreateRule,
  useDeleteRule,
  useRules,
  useUpdateRule,
} from "@/queries/rules";

type Selection =
  | { kind: "rule"; id: number }
  | { kind: "new"; scope: RuleScope };

type MobileView = "list" | "editor";

const route = getRouteApi("/rules");

function selectionKey(selection: Selection): string {
  return selection.kind === "rule"
    ? `rule:${selection.id}`
    : `new:${formatRuleScope(selection.scope)}`;
}

export function RulesPage() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const { scope: scopeParam } = route.useSearch();
  const rulesQuery = useRules();
  const groupsQuery = useGroups();
  const { feeds, getFeedById } = useFeedLookup();
  const createRule = useCreateRule();
  const updateRule = useUpdateRule();
  const deleteRule = useDeleteRule();
  const applyRule = useApplyRule();

  const rules = rulesQuery.data ?? [];
  const groups = groupsQuery.data ?? [];

  const [selection, setSelection] = useState<Selection | null>(() =>
    scopeParam
      ? { kind: "new", scope: parseRuleScope(scopeParam) }
      : null,
  );
  const [mobileView, setMobileView] = useState<MobileView>(() =>
    scopeParam ? "editor" : "list",
  );
  const [dirty, setDirty] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [pendingSelection, setPendingSelection] =
    useState<Selection | null>(null);
  const [editorVersion, setEditorVersion] = useState(0);

  const selectedRule =
    selection?.kind === "rule"
      ? (rules.find((rule) => rule.id === selection.id) ?? null)
      : null;

  const scopeLabel = useCallback(
    (scope: RuleScope) => {
      if (scope.kind === "all") return t("rules.scope.all");
      if (scope.kind === "group") {
        const group = groups.find((item) => item.id === scope.id);
        return group
          ? t("rules.scope.group", { name: group.name })
          : t("rules.scope.unknownGroup", { id: scope.id });
      }
      return (
        getFeedById(scope.id)?.name ??
        t("rules.scope.unknownFeed", { id: scope.id })
      );
    },
    [groups, getFeedById, t],
  );

  const getFeedName = useCallback(
    (feedId: number) => getFeedById(feedId)?.name ?? t("search.unknownFeed"),
    [getFeedById, t],
  );

  const scopeEntries = useMemo<RuleScopeEntry[]>(() => {
    const groupNames = new Map(
      groups.map((group) => [group.id, group.name]),
    );
    return [
      { scope: { kind: "all" }, label: t("rules.scope.all") },
      ...groups.map((group) => ({
        scope: { kind: "group" as const, id: group.id },
        label: group.name,
      })),
      ...feeds.map((feed) => ({
        scope: { kind: "feed" as const, id: feed.id },
        label: feed.name,
        hint: groupNames.get(feed.group_id),
      })),
    ];
  }, [feeds, groups, t]);

  const openSelection = useCallback((next: Selection | null) => {
    setSelection(next);
    setDirty(false);
    setMobileView(next === null ? "list" : "editor");
  }, []);

  const isBusy = isSaving || deleteRule.isPending;

  const requestSelection = useCallback(
    (next: Selection) => {
      // Saving and deleting resolve into setSelection/openSelection; letting
      // the user switch context while they run would let the old request
      // overwrite the new selection.
      if (isBusy) return;
      if (selection !== null && selectionKey(selection) === selectionKey(next)) {
        setMobileView("editor");
        return;
      }
      if (dirty) {
        setPendingSelection(next);
        return;
      }
      openSelection(next);
    },
    [dirty, isBusy, openSelection, selection],
  );

  // Deep links (`/rules?scope=feed:1`) are one-shot: the initial state opens
  // the editor, later values (a shortcut clicked in the same tab) go through
  // the dirty guard, and clearing the parameter keeps a refresh from replaying
  // the shortcut and opening another blank rule.
  const handledScopeRef = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!scopeParam) {
      handledScopeRef.current = undefined;
      return;
    }
    if (scopeParam === handledScopeRef.current) return;
    handledScopeRef.current = scopeParam;
    requestSelection({ kind: "new", scope: parseRuleScope(scopeParam) });
    void navigate({ to: "/rules", search: {}, replace: true });
  }, [navigate, requestSelection, scopeParam]);

  useEffect(() => {
    if (
      selection?.kind !== "rule" ||
      rulesQuery.isLoading ||
      rulesQuery.isError
    ) {
      return;
    }
    if (rules.some((rule) => rule.id === selection.id)) return;
    openSelection(null);
  }, [
    openSelection,
    rules,
    rulesQuery.isError,
    rulesQuery.isLoading,
    selection,
  ]);

  const handleSave = async (
    draft: RuleDraft,
    applyToExisting: boolean,
  ): Promise<RuleSaveResult> => {
    const request = ruleDraftToRequest(draft);
    const editingId = selection?.kind === "rule" ? selection.id : null;

    setIsSaving(true);
    try {
      const saved: FilterRule =
        editingId === null
          ? await createRule.mutateAsync(request)
          : await updateRule.mutateAsync({ id: editingId, request });

      setEditorVersion((version) => version + 1);
      setSelection({ kind: "rule", id: saved.id });
      setDirty(false);
      setMobileView("editor");

      if (applyToExisting && saved.action !== "drop") {
        try {
          const result = await applyRule.mutateAsync(saved.id);
          toast.success(
            t("rules.toast.savedApplied", { count: result.changed }),
          );
        } catch {
          toast.error(t("rules.toast.applyFailed"));
        }
      } else {
        toast.success(
          editingId === null
            ? t("rules.toast.created")
            : t("rules.toast.updated"),
        );
      }
      return { ok: true };
    } catch (error) {
      // A pattern error belongs inline under the field; the editor receives it
      // through the result. Every other save error keeps the generic toast.
      if (getPatternErrorDetail(error) === null) {
        toast.error(t("rules.toast.saveFailed"));
      }
      return { ok: false, error };
    } finally {
      setIsSaving(false);
    }
  };

  const handleDelete = async (id: number) => {
    try {
      await deleteRule.mutateAsync(id);
      toast.success(t("rules.toast.deleted"));
      openSelection(null);
    } catch {
      toast.error(t("rules.toast.deleteFailed"));
    }
  };

  const handleCancel = () => {
    if (selection?.kind === "new") {
      openSelection(null);
      return;
    }
    setEditorVersion((version) => version + 1);
    setDirty(false);
  };

  const confirmDiscard = () => {
    const next = pendingSelection;
    setPendingSelection(null);
    if (next !== null) openSelection(next);
  };

  const editorKey =
    selection === null
      ? "none"
      : `${selectionKey(selection)}:${editorVersion}`;

  return (
    <AppLayout>
      <div className="flex h-full min-h-0 flex-col overflow-hidden">
        <ContentHeader>
          <div className="flex items-center gap-1">
            <SidebarTrigger />
            <h1 className="text-lg font-semibold">{t("rules.header")}</h1>
          </div>
          <div className="flex items-center gap-3">
            <span className="hidden text-sm text-muted-foreground sm:inline">
              {t("rules.count", { count: rules.length })}
            </span>
            <Button
              size="sm"
              disabled={isBusy}
              onClick={() =>
                requestSelection({ kind: "new", scope: { kind: "all" } })
              }
            >
              <Plus className="h-4 w-4" />
              {t("rules.new")}
            </Button>
          </div>
        </ContentHeader>

        <div className="flex min-h-0 flex-1">
          <RuleList
            rules={rules}
            isLoading={rulesQuery.isLoading}
            isError={rulesQuery.isError && rules.length === 0}
            onRetry={() => {
              void rulesQuery.refetch();
            }}
            selectedRuleId={
              selection?.kind === "rule" ? selection.id : null
            }
            newScope={
              selection?.kind === "new" ? selection.scope : null
            }
            scopeLabel={scopeLabel}
            onSelectRule={(rule) =>
              requestSelection({ kind: "rule", id: rule.id })
            }
            onNewRule={() =>
              requestSelection({ kind: "new", scope: { kind: "all" } })
            }
            onResumeNewRule={() => setMobileView("editor")}
            disabled={isBusy}
            mobileHidden={mobileView === "editor"}
          />

          <div
            className={cn(
              "min-h-0 min-w-0 flex-1",
              mobileView === "list" && "hidden md:block",
            )}
          >
            {selection === null ||
            (selection.kind === "rule" && selectedRule === null) ? (
              <div className="flex h-full flex-col items-center justify-center gap-2 text-sm text-muted-foreground">
                <ListFilter className="h-6 w-6" />
                {t("rules.selectPrompt")}
              </div>
            ) : (
              <RuleEditor
                key={editorKey}
                rule={selectedRule}
                initialScope={
                  selection.kind === "new"
                    ? selection.scope
                    : { kind: "all" }
                }
                scopeEntries={scopeEntries}
                scopeLabel={scopeLabel}
                getFeedName={getFeedName}
                onDirtyChange={setDirty}
                isSaving={isSaving}
                onSave={handleSave}
                onDelete={handleDelete}
                onCancel={handleCancel}
                onBack={() => {
                  if (!isBusy) setMobileView("list");
                }}
              />
            )}
          </div>
        </div>
      </div>

      <Dialog
        open={pendingSelection !== null}
        onOpenChange={(open) => {
          if (!open) setPendingSelection(null);
        }}
      >
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t("rules.discard.title")}</DialogTitle>
            <DialogDescription>
              {t("rules.discard.description")}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setPendingSelection(null)}>
              {t("common.cancel")}
            </Button>
            <Button variant="destructive" onClick={confirmDiscard}>
              {t("rules.discard.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </AppLayout>
  );
}
