import { useCallback, useMemo } from "react";
import type { ArticleFilter } from "@/lib/article-filter";
import type { Bookmark, Item, ReadScopePreview } from "@/lib/api";
import { setMarkReadModePreference } from "@/lib/settings-sync";
import { useReadStatePins } from "@/store/article-pins";
import {
  useMarkItemsRead,
  useMarkItemsUnread,
  useMarkReadScope,
} from "@/queries/items";
import { useCreateBookmark, useDeleteBookmark } from "@/queries/bookmarks";

interface UseArticleActionsOptions {
  feedId: number | null;
  groupId: number | null;
  articleFilter: ArticleFilter;
  starred: boolean;
  articles: Item[];
  isItemStarred: (itemId: number, link: string) => boolean;
  getBookmarkByItemId: (
    itemId: number,
    link: string,
  ) => Bookmark | undefined;
}

/**
 * Read/star actions shared by the article list and the open drawer. The
 * mutation is always preceded by pinning the loaded ids in the same turn so
 * the optimistic read flip cannot drop rows from the unread view before they
 * can be undone.
 */
export function useArticleActions({
  feedId,
  groupId,
  articleFilter,
  starred,
  articles,
  isItemStarred,
  getBookmarkByItemId,
}: UseArticleActionsOptions) {
  const markItemsRead = useMarkItemsRead();
  const markItemsUnread = useMarkItemsUnread();
  const markScopeRead = useMarkReadScope();
  const createBookmark = useCreateBookmark();
  const deleteBookmark = useDeleteBookmark();
  const { pinRead, unpinRead } = useReadStatePins({
    feedId,
    groupId,
    articleFilter,
  });

  const loadedUnreadIds = useMemo(
    () =>
      articles
        .filter((article) => article.unread && article.id > 0)
        .map((article) => article.id),
    [articles],
  );
  const loadedUnreadCount = loadedUnreadIds.length;

  // Synchronous variant for the auto-mark timer, which requires mutate and
  // pinRead in the same turn (see use-auto-mark-read.ts).
  const markRead = useCallback(
    (id: number) => {
      if (id <= 0) return;
      pinRead([id]);
      markItemsRead.mutate([id]);
    },
    [markItemsRead, pinRead],
  );

  const toggleRead = useCallback(
    async (article: Item) => {
      if (article.id <= 0) return;
      try {
        if (article.unread) {
          pinRead([article.id]);
          await markItemsRead.mutateAsync([article.id]);
        } else {
          await markItemsUnread.mutateAsync([article.id]);
          unpinRead([article.id]);
        }
      } catch (error) {
        console.error("Failed to toggle read status:", error);
      }
    },
    [markItemsRead, markItemsUnread, pinRead, unpinRead],
  );

  const toggleStar = useCallback(
    async (article: Item) => {
      try {
        if (isItemStarred(article.id, article.link)) {
          const bookmark = getBookmarkByItemId(article.id, article.link);
          if (bookmark) {
            await deleteBookmark.mutateAsync(bookmark.id);
          }
          return;
        }

        await createBookmark.mutateAsync(article);
      } catch (error) {
        console.error("Failed to toggle star:", error);
      }
    },
    [createBookmark, deleteBookmark, getBookmarkByItemId, isItemStarred],
  );

  const markLoaded = useCallback(async () => {
    void setMarkReadModePreference("loaded");
    if (loadedUnreadIds.length === 0) return;
    pinRead(loadedUnreadIds);
    try {
      await markItemsRead.mutateAsync(loadedUnreadIds);
    } catch (error) {
      console.error("Failed to mark loaded articles as read:", error);
    }
  }, [loadedUnreadIds, markItemsRead, pinRead]);

  const markAll = useCallback(
    async (preview: ReadScopePreview) => {
      void setMarkReadModePreference("all");
      if (preview.cutoff <= 0) return;
      pinRead(loadedUnreadIds);
      try {
        await markScopeRead.mutateAsync({
          feedId,
          groupId,
          starred,
          cutoff: preview.cutoff,
          loadedIds: loadedUnreadIds,
        });
      } catch (error) {
        console.error("Failed to mark all articles as read:", error);
      }
    },
    [feedId, groupId, loadedUnreadIds, markScopeRead, pinRead, starred],
  );

  return {
    loadedUnreadCount,
    isMarking:
      markItemsRead.isPending ||
      markItemsUnread.isPending ||
      markScopeRead.isPending,
    markRead,
    toggleRead,
    toggleStar,
    markLoaded,
    markAll,
  };
}
