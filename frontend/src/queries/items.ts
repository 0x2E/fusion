import {
  infiniteQueryOptions,
  queryOptions,
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
} from "@tanstack/react-query";
import {
  itemAPI,
  type Feed,
  type Item,
  type ListItemsParams,
  type MarkReadScopeRequest,
  type ReadScopeParams,
} from "@/lib/api";
import {
  normalizeItemFilters,
  normalizeReadScopeFilters,
  queryKeys,
  type ItemFilters,
  type NormalizedItemFilters,
  type NormalizedReadScopeFilters,
  type ReadScopeFilters,
} from "./keys";
import { usePreferencesStore } from "@/store/preferences";
import type { ArticleOrder } from "@/store/preferences";
import type { BookmarksInfiniteData } from "./bookmarks";
import { invalidateItemLists } from "@/lib/feed-pulls";

type ItemListResponse = Awaited<ReturnType<typeof itemAPI.list>>;
type ItemsInfiniteData = InfiniteData<ItemListResponse, string | null>;
type ItemsMutationContext = {
  prevItemLists: Array<[readonly unknown[], ItemsInfiniteData | undefined]>;
  prevItemDetails: Array<readonly [number, Item | undefined]>;
  prevFeeds: Feed[] | undefined;
  prevBookmarkLists: Array<
    [readonly unknown[], BookmarksInfiniteData | undefined]
  >;
};

export function buildReadScopeParams(
  filters: NormalizedReadScopeFilters,
): ReadScopeParams {
  const params: ReadScopeParams = {};
  if (filters.feedId) params.feed_id = filters.feedId;
  if (filters.groupId) params.group_id = filters.groupId;
  if (filters.starred) params.starred = true;
  return params;
}

export function buildListItemsParams(
  filters: NormalizedItemFilters,
  cursor: string | null,
  pageSize: number,
  order: ArticleOrder,
): ListItemsParams {
  const params: ListItemsParams = {
    limit: pageSize,
    order_by: "pub_date",
  };

  if (filters.feedId) params.feed_id = filters.feedId;
  if (filters.groupId) params.group_id = filters.groupId;
  if (filters.unread) params.unread = true;
  if (cursor) params.before = cursor;
  if (order === "oldest") params.direction = "asc";

  return params;
}

export const itemQueries = {
  list: (filters: ItemFilters, pageSize: number, order: ArticleOrder) => {
    const normalizedFilters = normalizeItemFilters(filters);

    return infiniteQueryOptions({
      queryKey: [
        ...queryKeys.items.lists(),
        normalizedFilters,
        pageSize,
        order,
      ],
      queryFn: async ({ pageParam }) =>
        itemAPI.list(
          buildListItemsParams(normalizedFilters, pageParam, pageSize, order),
        ),
      initialPageParam: null as string | null,
      getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    });
  },
  detail: (itemId: number) =>
    queryOptions({
      queryKey: queryKeys.items.detail(itemId),
      queryFn: async () => {
        const res = await itemAPI.get(itemId);
        return res.data;
      },
    }),
};

export function useItems(filters: ItemFilters, enabled = true) {
  const articlePageSize = usePreferencesStore((state) => state.articlePageSize);
  const articleOrder = usePreferencesStore((state) => state.articleOrder);
  return useInfiniteQuery({
    ...itemQueries.list(filters, articlePageSize, articleOrder),
    enabled,
  });
}

export function useItem(itemId: number | null, enabled = true) {
  return useQuery({
    ...itemQueries.detail(itemId ?? 0),
    enabled: enabled && itemId !== null && itemId > 0,
  });
}

// The header's "mark all" count and cutoff must come from one server snapshot:
// a later pull can insert items while the menu is open, and those must stay
// unread when the action runs.
export function useReadScopePreview(filters: ReadScopeFilters) {
  const normalized = normalizeReadScopeFilters(filters);
  return useQuery({
    queryKey: queryKeys.items.readScope(normalized),
    queryFn: async () => {
      const res = await itemAPI.readScopePreview(
        buildReadScopeParams(normalized),
      );
      return res.data ?? { count: 0, cutoff: 0 };
    },
    staleTime: 0,
  });
}

export function snapshotItemsMutationState(
  qc: QueryClient,
  ids: number[],
): ItemsMutationContext {
  return {
    prevItemLists: qc.getQueriesData<ItemsInfiniteData>({
      queryKey: queryKeys.items.lists(),
    }),
    prevItemDetails: ids.map(
      (id) =>
        [id, qc.getQueryData<Item>(queryKeys.items.detail(id))] as const,
    ),
    prevFeeds: qc.getQueryData<Feed[]>(queryKeys.feeds.list()),
    prevBookmarkLists: qc.getQueriesData<BookmarksInfiniteData>({
      queryKey: queryKeys.bookmarks.lists(),
    }),
  };
}

export function applyOptimisticItemReadState(
  qc: QueryClient,
  ids: number[],
  targetUnread: boolean,
  prevFeeds: Feed[] | undefined,
) {
  const idSet = new Set(ids);
  const feedDeltaMap = new Map<number, number>();
  const updatedItemsById = new Map<number, Item>();

  const toggledLinks = new Set<string>();
  for (const [, data] of qc.getQueriesData<ItemsInfiniteData>({
    queryKey: queryKeys.items.lists(),
  })) {
    for (const page of data?.pages ?? []) {
      for (const item of page.data) {
        if (idSet.has(item.id) && item.link !== "") {
          toggledLinks.add(item.link);
        }
      }
    }
  }
  for (const id of ids) {
    const item = qc.getQueryData<Item>(queryKeys.items.detail(id));
    if (item && item.link !== "") {
      toggledLinks.add(item.link);
    }
  }

  qc.setQueriesData<ItemsInfiniteData>(
    { queryKey: queryKeys.items.lists() },
    (old) => {
      if (!old) return old;

      return {
        ...old,
        pages: old.pages.map((page) => ({
          ...page,
          data: page.data.map((item) => {
            if (!idSet.has(item.id) || item.unread === targetUnread) {
              return item;
            }

            const updatedItem = { ...item, unread: targetUnread };
            // The same item can sit in several cached lists (unread, all,
            // per-feed); the feed's unread count moves once per item.
            if (!updatedItemsById.has(item.id)) {
              const delta = targetUnread ? 1 : -1;
              feedDeltaMap.set(
                item.feed_id,
                (feedDeltaMap.get(item.feed_id) ?? 0) + delta,
              );
              updatedItemsById.set(item.id, updatedItem);
            }
            return updatedItem;
          }),
        })),
      };
    },
  );

  for (const id of ids) {
    const optimisticItem = updatedItemsById.get(id);
    qc.setQueryData<Item>(queryKeys.items.detail(id), (old) =>
      old
        ? old.unread !== targetUnread
          ? { ...old, unread: targetUnread }
          : old
        : optimisticItem,
    );
  }

  if (prevFeeds && feedDeltaMap.size > 0) {
    qc.setQueryData(queryKeys.feeds.list(), (old: Feed[] | undefined) =>
      old?.map((feed) => {
        const delta = feedDeltaMap.get(feed.id) ?? 0;
        if (delta === 0) return feed;

        return {
          ...feed,
          unread_count: Math.max(0, feed.unread_count + delta),
        };
      }),
    );
  }

  // Mirror the read-state change into bookmark caches so the starred view (which
  // renders bookmarks as articles) reflects the toggle without a refetch.
  qc.setQueriesData<BookmarksInfiniteData>(
    { queryKey: queryKeys.bookmarks.lists() },
    (old) => {
      if (!old) return old;
      let changed = false;
      const pages = old.pages.map((page) => {
        let pageChanged = false;
        const newData = page.data.map((bookmark) => {
          const matchesItem =
            (bookmark.item_id != null && idSet.has(bookmark.item_id)) ||
            (bookmark.link !== "" && toggledLinks.has(bookmark.link));
          if (matchesItem && bookmark.unread !== targetUnread) {
            pageChanged = true;
            return { ...bookmark, unread: targetUnread };
          }
          return bookmark;
        });
        if (!pageChanged) return page;
        changed = true;
        return { ...page, data: newData };
      });
      return changed ? { ...old, pages } : old;
    },
  );
}

export function rollbackItemsMutation(
  qc: QueryClient,
  context: ItemsMutationContext | undefined,
) {
  if (!context) return;

  for (const [key, data] of context.prevItemLists) {
    qc.setQueryData(key, data);
  }

  for (const [id, data] of context.prevItemDetails) {
    const key = queryKeys.items.detail(id);
    if (data === undefined) {
      qc.removeQueries({ queryKey: key, exact: true });
    } else {
      qc.setQueryData(key, data);
    }
  }

  if (context.prevFeeds) {
    qc.setQueryData(queryKeys.feeds.list(), context.prevFeeds);
  }

  for (const [key, data] of context.prevBookmarkLists) {
    qc.setQueryData(key, data);
  }
}

function useSetItemsReadState(targetUnread: boolean) {
  const qc = useQueryClient();

  return useMutation({
    mutationFn: async (ids: number[]) => {
      if (targetUnread) {
        await itemAPI.markUnread({ ids });
      } else {
        await itemAPI.markRead({ ids });
      }

      return ids;
    },
    onMutate: async (ids) => {
      await Promise.all([
        qc.cancelQueries({ queryKey: queryKeys.items.all }),
        qc.cancelQueries({ queryKey: queryKeys.feeds.all }),
      ]);

      const context = snapshotItemsMutationState(qc, ids);
      applyOptimisticItemReadState(qc, ids, targetUnread, context.prevFeeds);
      return context;
    },
    onError: (_error, _ids, context) => {
      rollbackItemsMutation(qc, context);
    },
    onSettled: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.feeds.all }),
        qc.invalidateQueries({ queryKey: queryKeys.items.readScopes() }),
      ]);
    },
  });
}

export function useMarkItemsRead() {
  return useSetItemsReadState(false);
}

export function useMarkItemsUnread() {
  return useSetItemsReadState(true);
}

export interface MarkReadScopeInput {
  feedId: number | null;
  groupId: number | null;
  starred: boolean;
  cutoff: number;
  loadedIds: number[];
}

export function buildMarkReadScopeRequest(
  input: MarkReadScopeInput,
): MarkReadScopeRequest {
  const data: MarkReadScopeRequest = { cutoff: input.cutoff };
  if (input.feedId) data.feed_id = input.feedId;
  if (input.groupId) data.group_id = input.groupId;
  if (input.starred) data.starred = true;
  return data;
}

// Marks every unread item in the view up to the server-provided cutoff. Only
// loaded ids are optimistically flipped; unloaded rows are reconciled by
// invalidation so the list does not need to know every page.
export function useMarkReadScope() {
  const qc = useQueryClient();

  return useMutation({
    mutationFn: async (input: MarkReadScopeInput) => {
      await itemAPI.markReadScope(buildMarkReadScopeRequest(input));
      return input;
    },
    onMutate: async (input) => {
      await Promise.all([
        qc.cancelQueries({ queryKey: queryKeys.items.all }),
        qc.cancelQueries({ queryKey: queryKeys.feeds.all }),
      ]);

      const context = snapshotItemsMutationState(qc, input.loadedIds);
      applyOptimisticItemReadState(
        qc,
        input.loadedIds,
        false,
        context.prevFeeds,
      );
      return context;
    },
    onError: (_error, _input, context) => {
      rollbackItemsMutation(qc, context);
    },
    onSettled: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.feeds.all }),
        qc.invalidateQueries({ queryKey: queryKeys.bookmarks.all }),
      ]);
      invalidateItemLists(qc);
    },
  });
}
