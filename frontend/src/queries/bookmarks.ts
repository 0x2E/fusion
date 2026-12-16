import { useCallback, useMemo } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQueryClient,
  type InfiniteData,
  type QueryClient,
} from "@tanstack/react-query";
import {
  bookmarkAPI,
  type Bookmark,
  type Item,
  type PaginatedListResponse,
} from "@/lib/api";
import {
  normalizeBookmarkFilters,
  queryKeys,
  type BookmarkFilters,
  type NormalizedBookmarkFilters,
} from "./keys";
import { usePreferencesStore } from "@/store/preferences";
import type { ArticleOrder } from "@/store/preferences";

// The lookup query (star icons + sidebar count) fetches a large first page so
// most users' bookmarks are covered in a single request. 100 is also the
// backend per-request cap, so it is the natural chunk size.
const BOOKMARK_LOOKUP_PAGE_SIZE = 100;

type BookmarkListResponse = PaginatedListResponse<Bookmark>;
export type BookmarksInfiniteData = InfiniteData<BookmarkListResponse, string | null>;

export function resolveBookmarkItemId(bookmark: Bookmark): number {
  return bookmark.item_id ?? -bookmark.id;
}

function bookmarksShareIdentity(a: Bookmark, b: Bookmark): boolean {
  return (
    a.id === b.id ||
    (a.item_id != null && a.item_id === b.item_id) ||
    (a.link !== "" && a.link === b.link)
  );
}

// Matches a bookmark to an item by item_id or by a shared non-empty link; an
// empty link never matches by link, mirroring the backend identity rule.
export function createBookmarkMatcher(bookmarks: Bookmark[]) {
  const byItemId = new Map<number, Bookmark>();
  const byLink = new Map<string, Bookmark>();
  for (const bookmark of bookmarks) {
    byItemId.set(resolveBookmarkItemId(bookmark), bookmark);
    if (bookmark.link !== "") {
      byLink.set(bookmark.link, bookmark);
    }
  }

  return (itemId: number, link = ""): Bookmark | undefined => {
    const byId = byItemId.get(itemId);
    if (byId) return byId;
    return link !== "" ? byLink.get(link) : undefined;
  };
}

export function buildListBookmarksParams(
  filters: NormalizedBookmarkFilters,
  cursor: string | null,
  pageSize: number,
  order: ArticleOrder,
) {
  const params: Parameters<typeof bookmarkAPI.list>[0] = {
    limit: pageSize,
  };
  if (filters.feedId) params.feed_id = filters.feedId;
  if (filters.groupId) params.group_id = filters.groupId;
  if (cursor) params.before = cursor;
  if (order === "oldest") params.direction = "asc";
  return params;
}

// useBookmarks is the shared infinite query over bookmarks. Callers pass the
// filters and page size that fit their use case (lookup vs. starred list).
function useBookmarks(
  filters: BookmarkFilters,
  pageSize: number,
  order: ArticleOrder,
  enabled = true,
) {
  const normalized = normalizeBookmarkFilters(filters);
  return useInfiniteQuery({
    queryKey: queryKeys.bookmarks.list(normalized, pageSize, order),
    queryFn: async ({ pageParam }) =>
      bookmarkAPI.list(
        buildListBookmarksParams(normalized, pageParam, pageSize, order),
      ),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    staleTime: Number.POSITIVE_INFINITY,
    enabled,
  });
}

// useBookmarkLookup powers star indicators and the sidebar starred count.
// It is intentionally unfiltered so star state is consistent across views;
// the first page (up to BOOKMARK_LOOKUP_PAGE_SIZE) covers the common case and
// `total` always reflects the true global count.
export function useBookmarkLookup() {
  // The lookup only needs the newest first page; it must not follow the
  // article order preference or it could miss recently starred bookmarks.
  const query = useBookmarks({}, BOOKMARK_LOOKUP_PAGE_SIZE, "newest");

  const bookmarks = useMemo(
    () => query.data?.pages.flatMap((p) => p.data) ?? [],
    [query.data],
  );
  const total = query.data?.pages.at(-1)?.total ?? 0;

  const findBookmark = useMemo(
    () => createBookmarkMatcher(bookmarks),
    [bookmarks],
  );

  const isItemStarred = useCallback(
    (itemId: number, link = "") => findBookmark(itemId, link) !== undefined,
    [findBookmark],
  );

  const getBookmarkByItemId = useCallback(
    (itemId: number, link = "") => findBookmark(itemId, link),
    [findBookmark],
  );

  return { bookmarks, total, isItemStarred, getBookmarkByItemId };
}

export interface StarredItemsResult {
  items: Item[];
  bookmarks: Bookmark[];
  hasNextPage: boolean;
  isLoading: boolean;
  isFetchingNextPage: boolean;
  fetchNextPage: () => void;
}

// useStarredItems is the paginated, server-filtered starred list. Filtering by
// feed/group is pushed to the backend, so pagination is correct in every scope.
export function useStarredItems(
  filters: BookmarkFilters,
  enabled = true,
): StarredItemsResult {
  const pageSize = usePreferencesStore((state) => state.articlePageSize);
  const articleOrder = usePreferencesStore((state) => state.articleOrder);
  const query = useBookmarks(filters, pageSize, articleOrder, enabled);

  const bookmarks = useMemo(
    () => query.data?.pages.flatMap((p) => p.data) ?? [],
    [query.data],
  );

  const items = useMemo<Item[]>(
    () =>
      bookmarks.map((bookmark) => ({
        id: bookmark.item_id ?? -bookmark.id,
        feed_id: bookmark.feed_id ?? 0,
        guid: bookmark.link || `bookmark:${bookmark.id}`,
        title: bookmark.title,
        link: bookmark.link,
        content: bookmark.content,
        pub_date: bookmark.pub_date,
        unread: bookmark.unread,
        created_at: bookmark.created_at,
      })),
    [bookmarks],
  );

  return {
    items,
    bookmarks,
    hasNextPage: query.hasNextPage,
    isLoading: query.isLoading,
    isFetchingNextPage: query.isFetchingNextPage,
    fetchNextPage: () => void query.fetchNextPage(),
  };
}

// The list key ends with the chosen order (see queryKeys.bookmarks.list). A
// bookmark is the newest one by creation, so it only belongs at the head of a
// newest-first list; an oldest-first list must wait for the invalidation after
// the mutation.
function isNewestFirstBookmarkList(key: readonly unknown[]): boolean {
  return key.at(-1) === "newest";
}

// Optimistically inserts/updates the bookmark across ALL newest-first list
// caches (including feed/group-filtered variants, and the lookup). A filtered
// cache may not belong to the new bookmark; onSettled below invalidates and
// reconciles. Oldest-first caches are left to that invalidation.
export function applyCreatedBookmark(
  qc: QueryClient,
  bookmark: Bookmark,
): void {
  for (const [key, old] of qc.getQueriesData<BookmarksInfiniteData>({
    queryKey: queryKeys.bookmarks.lists(),
  })) {
    if (!old || !isNewestFirstBookmarkList(key)) {
      continue;
    }

    const pages = [...old.pages];
    const first = pages[0];
    if (!first) {
      continue;
    }

    const index = first.data.findIndex((b) =>
      bookmarksShareIdentity(b, bookmark),
    );
    if (index !== -1) {
      const data = [...first.data];
      data[index] = bookmark;
      pages[0] = { ...first, data };
    } else {
      pages[0] = {
        ...first,
        data: [bookmark, ...first.data],
        total: first.total + 1,
      };
    }
    qc.setQueryData(key, { ...old, pages });
  }
}

export function useCreateBookmark() {
  const qc = useQueryClient();

  return useMutation({
    mutationFn: async (item: Item) => {
      // item_id mode: the backend snapshots link/title/content/feed_name
      // from the item itself, which is always fresher than client copies.
      const res = await bookmarkAPI.create({ item_id: item.id });
      return res.data!;
    },
    onSuccess: (bookmark) => {
      applyCreatedBookmark(qc, bookmark);
    },
    onSettled: () => {
      qc.invalidateQueries({ queryKey: queryKeys.bookmarks.all });
      qc.invalidateQueries({ queryKey: queryKeys.items.readScopes() });
    },
  });
}

export function useDeleteBookmark() {
  const qc = useQueryClient();

  return useMutation({
    mutationFn: async (bookmarkId: number) => {
      await bookmarkAPI.delete(bookmarkId);
      return bookmarkId;
    },
    onSuccess: (bookmarkId) => {
      // Optimistically remove from every bookmark list cache (filtered or not);
      // onSettled below re-fetches to correct any cross-filter drift.
      qc.setQueriesData<BookmarksInfiniteData>(
        { queryKey: queryKeys.bookmarks.lists() },
        (old) => {
          if (!old) return old;
          const pages = old.pages.map((page) => {
            const newData = page.data.filter((b) => b.id !== bookmarkId);
            if (newData.length === page.data.length) return page;
            return {
              ...page,
              data: newData,
              total: Math.max(0, page.total - 1),
            };
          });
          return { ...old, pages };
        },
      );
    },
    onSettled: () => {
      qc.invalidateQueries({ queryKey: queryKeys.bookmarks.all });
      qc.invalidateQueries({ queryKey: queryKeys.items.readScopes() });
    },
  });
}
