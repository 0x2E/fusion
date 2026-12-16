import { useEffect, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { ArrowUpDown, CheckCheck, ChevronDown, Loader2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ArticleItem } from "./article-item";
import { ContentHeader } from "@/components/layout/content-header";
import { SidebarTrigger } from "@/components/layout/sidebar-trigger";
import { useArticleNavigation } from "@/hooks/use-keyboard";
import { useUrlState } from "@/hooks/use-url-state";
import type { ArticleFilter } from "@/lib/article-filter";
import { useArticleActions } from "@/hooks/use-article-actions";
import { useArticleList } from "@/hooks/use-article-list";
import { useReadScopePreview } from "@/queries/items";
import { useFeedLookup } from "@/queries/feeds";
import { useGroups } from "@/queries/groups";
import { getFaviconUrl } from "@/lib/api/favicon";
import { useI18n } from "@/lib/i18n";
import { setArticleOrderPreference } from "@/lib/settings-sync";
import { articleListKey, useArticlePinsStore } from "@/store/article-pins";
import { usePreferencesStore } from "@/store/preferences";
import { setViewedUnreadList } from "@/lib/viewed-unread-list";
import type { ReadScopePreview } from "@/lib/api";
import type { ArticleOrder } from "@/store/preferences";

export function ArticleList() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const {
    articleFilter,
    setArticleFilter,
    selectedFeedId,
    selectedGroupId,
    selectedArticleId,
    setSelectedArticle,
  } = useUrlState();

  const {
    articles,
    hasMore,
    isLoading,
    isLoadingMore,
    fetchNextPage,
    isItemStarred,
    getBookmarkByItemId,
  } = useArticleList({
    feedId: selectedFeedId,
    groupId: selectedGroupId,
    articleFilter,
  });

  const articleOrder = usePreferencesStore((state) => state.articleOrder);
  const markReadMode = usePreferencesStore((state) => state.markReadMode);

  const { data: groups = [] } = useGroups();
  const { feeds, getFeedById, isLoading: isFeedsLoading } = useFeedLookup();
  const isStarredView = articleFilter === "starred";
  const {
    loadedUnreadCount,
    isMarking,
    toggleRead,
    toggleStar,
    markLoaded,
    markAll,
  } = useArticleActions({
    feedId: selectedFeedId,
    groupId: selectedGroupId,
    articleFilter,
    starred: isStarredView,
    articles,
    isItemStarred,
    getBookmarkByItemId,
  });
  const readScopePreview = useReadScopePreview({
    feedId: selectedFeedId,
    groupId: selectedGroupId,
    starred: isStarredView,
  });
  const scopePreview = readScopePreview.data;
  const canMarkAll = scopePreview !== undefined;
  const [confirmMarkAll, setConfirmMarkAll] =
    useState<ReadScopePreview | null>(null);

  const pinsKey = articleListKey(selectedFeedId, selectedGroupId, articleFilter);
  const clearPins = useArticlePinsStore((s) => s.clearPins);

  // Leaving this exact list (filter/feed/group change or unmount) commits the
  // read markings: pinned rows stop being shown in the unread view. Only the
  // list itself clears pins — the drawer stays mounted on other pages and must
  // not commit on its own lifecycle.
  useEffect(() => {
    return () => {
      clearPins(pinsKey);
    };
  }, [pinsKey, clearPins]);

  // The post-pull refresh must not refetch this list while it is being viewed,
  // or the grayed rows above would vanish before they can be undone.
  useEffect(() => {
    if (articleFilter !== "unread") return;
    setViewedUnreadList({
      feedId: selectedFeedId,
      groupId: selectedGroupId,
    });
    return () => setViewedUnreadList(null);
  }, [articleFilter, selectedFeedId, selectedGroupId]);

  const articleIds = articles.map((a) => a.id);
  useArticleNavigation(articleIds, {
    enabled: selectedArticleId === null,
  });

  // When every loaded row has been read away (hidden from the unread view),
  // keep pulling deeper pages instead of dead-ending on an empty list while
  // the server still has unread items.
  useEffect(() => {
    if (isLoading || isLoadingMore) return;
    if (articles.length === 0 && hasMore) {
      fetchNextPage();
    }
  }, [articles.length, hasMore, isLoading, isLoadingMore, fetchNextPage]);

  let title = t("article.list.all");
  if (selectedFeedId) {
    const feed = getFeedById(selectedFeedId);
    title = feed?.name ?? t("article.feedFallback");
  } else if (selectedGroupId) {
    const group = groups.find((g) => g.id === selectedGroupId);
    title = group?.name ?? t("article.groupFallback");
  }

  const hasNoFeeds = !isFeedsLoading && feeds.length === 0;

  const orderItems: Array<{ value: ArticleOrder; label: string }> = [
    { value: "newest", label: t("article.list.newest") },
    { value: "oldest", label: t("article.list.oldest") },
  ];

  const runMarkAll = (preview: ReadScopePreview) => {
    if (preview.count > loadedUnreadCount) {
      setConfirmMarkAll(preview);
      return;
    }
    void markAll(preview);
  };

  const handleMainMarkRead = () => {
    if (markReadMode === "all") {
      if (scopePreview) runMarkAll(scopePreview);
      return;
    }
    void markLoaded();
  };

  const persistedModeLabel =
    markReadMode === "all"
      ? t("article.list.markAllRead")
      : t("article.list.markLoadedAsRead");
  const mainDisabled =
    isMarking ||
    (markReadMode === "all"
      ? !canMarkAll || scopePreview.count === 0
      : loadedUnreadCount === 0);

  return (
    <>
      <div className="flex h-full flex-col">
        <ContentHeader>
          <div className="flex min-w-0 items-center gap-1">
            <SidebarTrigger />
            <h2 className="truncate text-lg font-semibold">{title}</h2>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <div className="flex shrink-0 items-center">
              <Button
                variant="outline"
                size="sm"
                onClick={handleMainMarkRead}
                disabled={mainDisabled}
                aria-label={persistedModeLabel}
                className="gap-1.5 rounded-r-none border-r-0 text-xs"
              >
                <CheckCheck className="h-4 w-4" />
                <span className="hidden sm:inline">{persistedModeLabel}</span>
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button
                      variant="outline"
                      size="sm"
                      aria-label={t("article.list.markReadMenu")}
                      className="rounded-l-none px-2"
                    >
                      <ChevronDown className="h-4 w-4" />
                    </Button>
                  }
                />
                <DropdownMenuContent align="end" className="w-auto min-w-56">
                  <DropdownMenuItem
                    disabled={isMarking || loadedUnreadCount === 0}
                    onClick={() => void markLoaded()}
                  >
                    {t("article.list.markLoadedAsReadCount", {
                      count: loadedUnreadCount,
                    })}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    disabled={
                      !canMarkAll || isMarking || scopePreview.count === 0
                    }
                    onClick={() => {
                      if (scopePreview) runMarkAll(scopePreview);
                    }}
                  >
                    {scopePreview
                      ? t("article.list.markAllReadCount", {
                          count: scopePreview.count,
                        })
                      : t("article.list.markAllRead")}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
        </ContentHeader>

      {/* Article area with filter tabs */}
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden px-4 py-4 sm:px-6">
        {/* Filter tabs and order - hidden when there is nothing to list */}
        {!hasNoFeeds && (articles.length > 0 || articleFilter !== "all") && (
          // Filter and order both shape how this list is shown, so they sit
          // together above it; the header keeps actions that change data.
          <div className="flex items-center justify-between gap-2">
            <Tabs
              value={articleFilter}
              onValueChange={(v) => setArticleFilter(v as ArticleFilter)}
            >
              <TabsList>
                <TabsTrigger value="all">{t("article.filter.all")}</TabsTrigger>
                <TabsTrigger value="unread">
                  {t("article.filter.unread")}
                </TabsTrigger>
                <TabsTrigger value="starred">
                  {t("article.filter.starred")}
                </TabsTrigger>
              </TabsList>
            </Tabs>
            <Select
              items={orderItems}
              value={articleOrder}
              onValueChange={(value) => {
                if (value) void setArticleOrderPreference(value);
              }}
            >
              <SelectTrigger
                size="sm"
                className="text-xs"
                aria-label={t("article.list.sortOrder")}
              >
                <ArrowUpDown className="text-muted-foreground" />
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {orderItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}

            {/* Article list */}
        <ScrollArea className="min-h-0 flex-1">
          <div>
            {isLoading || (articles.length === 0 && hasMore) ? (
              <div className="space-y-2 p-2">
                {[1, 2, 3, 4, 5].map((i) => (
                  <div
                    key={i}
                    className="h-24 animate-pulse rounded-md bg-accent"
                  />
                ))}
              </div>
            ) : articles.length === 0 ? (
              hasNoFeeds ? (
                <div className="flex flex-col items-center justify-center gap-3 py-12 text-center">
                  <p className="text-sm text-muted-foreground">
                    {t("article.list.noFeeds")}
                  </p>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => navigate({ to: "/feeds" })}
                  >
                    {t("article.list.openFeedManagement")}
                  </Button>
                </div>
              ) : (
                <div className="flex flex-col items-center justify-center py-12 text-center">
                  <p className="text-sm text-muted-foreground">
                    {t("article.list.noArticles")}
                  </p>
                </div>
              )
            ) : (
              <>
                {articles.map((article) => {
                  const feed = getFeedById(article.feed_id);
                  const bookmark = getBookmarkByItemId(article.id, article.link);

                  return (
                    <ArticleItem
                      key={article.id}
                      article={article}
                      selectedArticleId={selectedArticleId}
                      onSelectArticle={setSelectedArticle}
                      onToggleRead={toggleRead}
                      onToggleStar={toggleStar}
                      canToggleRead={article.id > 0}
                      isStarred={isItemStarred(article.id, article.link)}
                      feedName={feed?.name ?? bookmark?.feed_name ?? t("common.unknown")}
                      feedFaviconUrl={
                        feed ? getFaviconUrl(feed.link, feed.site_url) : null
                      }
                    />
                  );
                })}
                {hasMore && (
                  <div className="flex justify-center py-4">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => fetchNextPage()}
                      disabled={isLoadingMore}
                      className="gap-2"
                    >
                      {isLoadingMore && (
                        <Loader2 className="h-4 w-4 animate-spin" />
                      )}
                      {isLoadingMore
                        ? t("article.list.loading")
                        : t("article.list.loadMore")}
                    </Button>
                  </div>
                )}
              </>
            )}
          </div>
        </ScrollArea>
      </div>
      </div>
      <Dialog
        open={confirmMarkAll !== null}
        onOpenChange={(open) => {
          if (!open) setConfirmMarkAll(null);
        }}
      >
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>{t("article.list.markAllConfirm.title")}</DialogTitle>
            <DialogDescription>
              {t(
                isStarredView
                  ? "article.list.markAllConfirm.descriptionStarred"
                  : "article.list.markAllConfirm.description",
                {
                  count: confirmMarkAll?.count ?? 0,
                  scope: title,
                },
              )}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setConfirmMarkAll(null)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              onClick={() => {
                const pending = confirmMarkAll;
                setConfirmMarkAll(null);
                if (pending) void markAll(pending);
              }}
            >
              {t("article.list.markAllConfirm.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
