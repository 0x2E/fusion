import type { ArticleOrder } from "@/store/preferences";

export interface ItemFilters {
  feedId?: number | null;
  groupId?: number | null;
  unread?: boolean;
}

export interface NormalizedItemFilters {
  feedId: number | null;
  groupId: number | null;
  unread: boolean;
}

export function normalizeItemFilters(
  filters: ItemFilters,
): NormalizedItemFilters {
  return {
    feedId: filters.feedId ?? null,
    groupId: filters.groupId ?? null,
    unread: filters.unread ?? false,
  };
}

export interface ReadScopeFilters {
  feedId?: number | null;
  groupId?: number | null;
  starred?: boolean;
}

export interface NormalizedReadScopeFilters {
  feedId: number | null;
  groupId: number | null;
  starred: boolean;
}

export function normalizeReadScopeFilters(
  filters: ReadScopeFilters,
): NormalizedReadScopeFilters {
  return {
    feedId: filters.feedId ?? null,
    groupId: filters.groupId ?? null,
    starred: filters.starred ?? false,
  };
}

export interface BookmarkFilters {
  feedId?: number | null;
  groupId?: number | null;
}

export interface NormalizedBookmarkFilters {
  feedId: number | null;
  groupId: number | null;
}

export function normalizeBookmarkFilters(
  filters: BookmarkFilters,
): NormalizedBookmarkFilters {
  return {
    feedId: filters.feedId ?? null,
    groupId: filters.groupId ?? null,
  };
}

export const queryKeys = {
  app: {
    all: ["app"] as const,
    info: () => [...queryKeys.app.all, "info"] as const,
  },
  groups: {
    all: ["groups"] as const,
    list: () => [...queryKeys.groups.all, "list"] as const,
  },
  feeds: {
    all: ["feeds"] as const,
    list: () => [...queryKeys.feeds.all, "list"] as const,
  },
  items: {
    all: ["items"] as const,
    lists: () => [...queryKeys.items.all, "list"] as const,
    list: (filters: ItemFilters) =>
      [...queryKeys.items.all, "list", normalizeItemFilters(filters)] as const,
    readScopes: () => [...queryKeys.items.all, "read-scope"] as const,
    readScope: (filters: NormalizedReadScopeFilters) =>
      [...queryKeys.items.readScopes(), filters] as const,
    details: () => [...queryKeys.items.all, "detail"] as const,
    detail: (id: number) => [...queryKeys.items.all, "detail", id] as const,
  },
  bookmarks: {
    all: ["bookmarks"] as const,
    lists: () => [...queryKeys.bookmarks.all, "list"] as const,
    // The reader order is the last segment: the optimistic insert relies on
    // that position, so build the key here rather than by hand.
    list: (
      filters: NormalizedBookmarkFilters,
      pageSize: number,
      order: ArticleOrder,
    ) => [...queryKeys.bookmarks.lists(), filters, pageSize, order] as const,
  },
  rules: {
    all: ["rules"] as const,
    list: () => [...queryKeys.rules.all, "list"] as const,
  },
};
