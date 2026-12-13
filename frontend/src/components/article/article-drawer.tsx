import {
  Circle,
  CircleCheck,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Maximize2,
  Minimize2,
  Star,
  X,
} from "lucide-react";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { Button, buttonVariants } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useUrlState } from "@/hooks/use-url-state";
import type { Item } from "@/lib/api";
import {
  useItem,
  useMarkItemsRead,
  useMarkItemsUnread,
} from "@/queries/items";
import { useFeedLookup } from "@/queries/feeds";
import {
  useCreateBookmark,
  useDeleteBookmark,
} from "@/queries/bookmarks";
import { useArticleList } from "@/hooks/use-article-list";
import { useArticleNavigation } from "@/hooks/use-keyboard";
import { useIsMobile } from "@/hooks/use-mobile";
import { useAutoMarkRead } from "@/hooks/use-auto-mark-read";
import { MobileReaderBar } from "@/components/article/mobile-reader-bar";
import { ReadCountdownIcon } from "@/components/article/read-countdown-icon";
import { useI18n } from "@/lib/i18n";
import { cn, formatDate } from "@/lib/utils";
import { processArticleContent } from "@/lib/content";
import { getFaviconUrl } from "@/lib/api/favicon";
import { FeedFavicon } from "@/components/feed/feed-favicon";
import { toSafeExternalUrl } from "@/lib/safe-url";
import { setReaderLayoutPreference } from "@/lib/settings-sync";
import { useReadStatePins, usePreferencesStore } from "@/store";
import { autoMarkReadDelayMs } from "@/store/preferences";

export function ArticleDrawer() {
  const { t } = useI18n();
  const {
    selectedArticleId,
    setSelectedArticle,
    setSelectedFeed,
    selectedFeedId,
    selectedGroupId,
    articleFilter,
  } = useUrlState();
  const { getFeedById } = useFeedLookup();

  const { articles, isStarredMode, isItemStarred, getBookmarkByItemId } =
    useArticleList({
      feedId: selectedFeedId,
      groupId: selectedGroupId,
      articleFilter,
    });

  const markRead = useMarkItemsRead();
  const markUnread = useMarkItemsUnread();
  const createBookmark = useCreateBookmark();
  const deleteBookmark = useDeleteBookmark();

  const { pinRead, unpinRead } = useReadStatePins({
    feedId: selectedFeedId,
    groupId: selectedGroupId,
    articleFilter,
  });

  const articleIds = articles.map((a) => a.id);

  const storeArticle = selectedArticleId
    ? (articles.find((i) => i.id === selectedArticleId) ?? null)
    : null;

  const shouldFetchArticle =
    selectedArticleId !== null &&
    selectedArticleId > 0 &&
    (isStarredMode || storeArticle === null);
  const { data: fetchedArticle } = useItem(
    selectedArticleId,
    shouldFetchArticle,
  );

  const article: Item | null =
    (isStarredMode ? fetchedArticle ?? storeArticle : storeArticle ?? fetchedArticle) ??
    null;
  // Read state comes from the in-hand row (list/bookmark cache), not the
  // detail refetch: in starred mode the fetched detail can disagree with the
  // row, and the header toggle, the auto-mark timer, and the veto must all
  // watch the same unread bit or a manual mark-unread gets overwritten.
  const readArticle = storeArticle ?? fetchedArticle ?? null;
  const canToggleRead = readArticle !== null && readArticle.id > 0;
  const feed = article ? getFeedById(article.feed_id) : null;
  const bookmark = article ? getBookmarkByItemId(article.id) : null;
  const starred = article ? isItemStarred(article.id) : false;
  const safeArticleLink = article ? toSafeExternalUrl(article.link) : null;

  const autoMarkRead = usePreferencesStore((s) => s.autoMarkRead);
  const autoMarkDelayMs = autoMarkReadDelayMs(autoMarkRead);
  const readerLayout = usePreferencesStore((s) => s.readerLayout);
  const isMobile = useIsMobile();
  // Mobile keeps the full-width side drawer and hides the toggle; the stored
  // choice is untouched and applies again on a wider viewport.
  const isCentered = !isMobile && readerLayout === "center";

  // The target is not gated on the setting: null means the drawer left the
  // article, which is exactly the event that must clear the veto. "Feature
  // off" travels as delayMs === null instead.
  const autoMarkCountdown = useAutoMarkRead({
    target:
      readArticle && readArticle.id > 0
        ? { id: readArticle.id, unread: readArticle.unread }
        : null,
    delayMs: autoMarkDelayMs,
    // mutate and pinRead must share one synchronous turn (see hook docs).
    onMarkRead: (id) => {
      markRead.mutate([id]);
      pinRead([id]);
    },
    hasPendingMutation: () => markRead.isPending || markUnread.isPending,
  });

  const handleOpenChange = (open: boolean) => {
    if (!open) {
      setSelectedArticle(null);
    }
  };

  const handleToggleRead = async () => {
    if (!readArticle || !canToggleRead) return;
    try {
      if (readArticle.unread) {
        // Pin before the request: the optimistic unread flip drops the row
        // from the unread list (and with it this drawer's content) until
        // the pin lands — the await would flash a blank pane.
        pinRead([readArticle.id]);
        await markRead.mutateAsync([readArticle.id]);
      } else {
        await markUnread.mutateAsync([readArticle.id]);
        unpinRead([readArticle.id]);
      }
    } catch (error) {
      console.error("Failed to toggle read status:", error);
    }
  };

  const handleToggleStar = async () => {
    if (!article) return;
    try {
      if (starred) {
        const bookmark = getBookmarkByItemId(article.id);
        if (bookmark) {
          await deleteBookmark.mutateAsync(bookmark.id);
        }
      } else {
        await createBookmark.mutateAsync(article);
      }
    } catch (error) {
      console.error("Failed to toggle star:", error);
    }
  };

  const handleOpenOriginal = () => {
    if (!safeArticleLink) return;
    window.open(safeArticleLink, "_blank", "noopener,noreferrer");
  };

  const handleOpenFeed = () => {
    if (!article || article.feed_id <= 0) return;
    setSelectedFeed(article.feed_id);
  };

  const handleToggleLayout = () => {
    void setReaderLayoutPreference(isCentered ? "side" : "center");
  };

  const getLinkDomain = (url: string) => {
    try {
      return new URL(url).hostname;
    } catch {
      return url;
    }
  };

  const { goToNext, goToPrevious, hasNext, hasPrevious } =
    useArticleNavigation(articleIds, {
      enabled: selectedArticleId !== null,
      onToggleRead: () => {
        void handleToggleRead();
      },
      onToggleStar: () => {
        void handleToggleStar();
      },
      onOpenOriginal: handleOpenOriginal,
    });

  const actions = (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={handleToggleRead}
        disabled={!canToggleRead}
        className="h-auto gap-1.5 px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground"
      >
        {autoMarkCountdown ? (
          <ReadCountdownIcon countdown={autoMarkCountdown} />
        ) : (readArticle?.unread ?? false) ? (
          <Circle className="h-4 w-4 text-muted-foreground" />
        ) : (
          <CircleCheck className="h-4 w-4 text-primary" />
        )}
        {(readArticle?.unread ?? false)
          ? t("article.action.markRead")
          : t("article.action.markUnread")}
      </Button>
      <Button
        variant="outline"
        size="sm"
        onClick={handleToggleStar}
        className="h-auto gap-1.5 px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground"
      >
        <Star
          className={`h-4 w-4 ${starred ? "fill-current text-amber-500" : ""}`}
        />
        {starred ? t("article.action.unstar") : t("article.action.star")}
      </Button>
      {safeArticleLink ? (
        <a
          href={safeArticleLink}
          target="_blank"
          rel="noopener noreferrer"
          className={cn(
            buttonVariants({ variant: "outline", size: "sm" }),
            "h-auto gap-1.5 px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground",
          )}
        >
          <ExternalLink className="h-4 w-4" />
          {t("article.action.original")}
        </a>
      ) : (
        <Button
          variant="outline"
          size="sm"
          disabled
          className="h-auto gap-1.5 px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground"
        >
          <ExternalLink className="h-4 w-4" />
          {t("article.action.original")}
        </Button>
      )}
    </>
  );

  const prevButton = (
    <Button
      variant="outline"
      size="sm"
      onClick={goToPrevious}
      disabled={!hasPrevious()}
      className="h-auto gap-1.5 px-3 py-2 text-[13px] font-medium text-muted-foreground"
    >
      <ChevronLeft className="h-4 w-4" />
      {t("common.previous")}
    </Button>
  );

  const nextButton = (
    <Button
      variant="outline"
      size="sm"
      onClick={goToNext}
      disabled={!hasNext()}
      className="h-auto gap-1.5 px-3 py-2 text-[13px] font-medium text-muted-foreground"
    >
      {t("common.next")}
      <ChevronRight className="h-4 w-4" />
    </Button>
  );

  const layoutLabel = isCentered
    ? t("article.reader.side")
    : t("article.reader.center");

  const layoutToggle = (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={handleToggleLayout}
            aria-label={layoutLabel}
          />
        }
      >
        {isCentered ? (
          <Minimize2 className="h-[18px] w-[18px] text-muted-foreground" />
        ) : (
          <Maximize2 className="h-[18px] w-[18px] text-muted-foreground" />
        )}
      </TooltipTrigger>
      <TooltipContent side="bottom">{layoutLabel}</TooltipContent>
    </Tooltip>
  );

  const closeButton = (
    <Button
      variant="ghost"
      size="icon-sm"
      onClick={() => setSelectedArticle(null)}
      aria-label={t("common.cancel")}
    >
      <X className="h-[18px] w-[18px] text-muted-foreground" />
    </Button>
  );

  return (
    <Sheet open={selectedArticleId !== null} onOpenChange={handleOpenChange}>
      <SheetContent
        side="right"
        className={cn(
          "data-[side=right]:w-full p-0",
          isCentered
            ? "data-[side=right]:sm:max-w-none"
            : "data-[side=right]:sm:max-w-[max(840px,60vw)]",
        )}
        showCloseButton={false}
      >
        {article && (
          <div className="relative flex h-full flex-col">
            <SheetTitle className="sr-only">{article.title}</SheetTitle>

            {/* The cluster is deliberately outside the header, which exists
                only in the side layout, so switching layouts never unmounts
                the toggle and focus survives the switch. */}
            <div
              className={cn(
                "absolute top-3 right-4 z-10 flex items-center gap-2 sm:right-6",
                // Without the header the cluster floats over scrollable text;
                // the opaque surface keeps the ghost buttons readable. The
                // offsets absorb the padding so the buttons stay put.
                isCentered &&
                  "top-2 right-3 rounded-lg bg-popover p-1 shadow-sm ring-1 ring-border sm:right-5",
              )}
            >
              {!isMobile && layoutToggle}
              {closeButton}
            </div>

            {!isCentered && !isMobile && (
              <div className="flex min-h-14 items-center border-b py-3 pr-14 pl-4 sm:pr-28 sm:pl-6">
                {/* Wrapping keeps long-locale action rows clear of the
                    floating cluster on narrow phones. */}
                <div className="flex flex-wrap items-center gap-2">
                  {actions}
                </div>
              </div>
            )}

            <ScrollArea className="min-h-0 flex-1">
              <article
                className={cn(
                  "min-w-0",
                  isCentered
                    ? "mx-auto max-w-[720px] px-5 py-8 sm:py-12"
                    : "px-5 py-6 sm:px-12 sm:py-8",
                  // Mobile drops the header, so the title starts below the
                  // floating close button and the last lines stay clear of the
                  // floating bar. The side layout's sm:py padding would
                  // otherwise win above 640px.
                  isMobile && "pt-12 pb-24 sm:pt-12 sm:pb-24",
                )}
              >
                <div className="space-y-3">
                  <h1
                    className={cn(
                      "font-bold leading-[1.3]",
                      isCentered ? "text-[32px]" : "text-[28px]",
                    )}
                  >
                    {article.title}
                  </h1>
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                    {article.feed_id > 0 ? (
                      <button
                        type="button"
                        onClick={handleOpenFeed}
                        className="flex max-w-48 items-center gap-1.5 rounded bg-muted px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent"
                      >
                        {feed && (
                          <FeedFavicon
                            src={getFaviconUrl(feed.link, feed.site_url)}
                            className="h-3.5 w-3.5 rounded-sm"
                          />
                        )}
                        <span className="truncate hover:underline">
                          {feed?.name ?? bookmark?.feed_name ?? t("common.unknown")}
                        </span>
                      </button>
                    ) : (
                      <span className="flex max-w-48 items-center gap-1.5 rounded bg-muted px-2 py-1 text-xs font-medium text-muted-foreground">
                        <span className="truncate">
                          {bookmark?.feed_name ?? t("common.unknown")}
                        </span>
                      </span>
                    )}
                    <span className="text-muted-foreground">
                      {formatDate(article.pub_date)}
                    </span>
                    {safeArticleLink ? (
                      <a
                        href={safeArticleLink}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="truncate text-primary hover:underline"
                      >
                        {getLinkDomain(safeArticleLink)}
                      </a>
                    ) : null}
                  </div>
                </div>

                <div
                  className="typeset typeset-article mt-6 min-w-0 max-w-none"
                  dangerouslySetInnerHTML={{
                    __html: processArticleContent(
                      article.content,
                      safeArticleLink ?? undefined,
                    ),
                  }}
                />
              </article>
            </ScrollArea>

            {isMobile ? (
              <MobileReaderBar
                unread={readArticle?.unread ?? false}
                canToggleRead={canToggleRead}
                countdown={autoMarkCountdown}
                starred={starred}
                link={safeArticleLink}
                hasPrevious={hasPrevious()}
                hasNext={hasNext()}
                onPrevious={goToPrevious}
                onNext={goToNext}
                onToggleRead={() => void handleToggleRead()}
                onToggleStar={() => void handleToggleStar()}
              />
            ) : isCentered ? (
              // The actions sit between the navigation buttons so the reading
              // column, not a header, frames the whole reader.
              <div className="border-t px-4 py-3 sm:px-6">
                <div className="mx-auto flex max-w-[720px] items-center justify-between gap-2">
                  {prevButton}
                  <div className="flex items-center gap-2">{actions}</div>
                  {nextButton}
                </div>
              </div>
            ) : (
              <div className="flex items-center justify-between border-t px-4 py-3 sm:px-6">
                {prevButton}
                {nextButton}
              </div>
            )}
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}
