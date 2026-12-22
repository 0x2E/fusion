import { useMemo, useCallback } from "react";
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { feedAPI, type Feed } from "@/lib/api";
import {
  fetchFreshFeeds,
  invalidateItemLists,
  refreshAllBaselines,
  watchFeedPulls,
} from "@/lib/feed-pulls";
import { moveFeeds } from "@/lib/feed-move";
import { sortByName } from "@/lib/name-order";
import { usePreferencesStore } from "@/store/preferences";
import { queryKeys } from "./keys";

export const feedQueries = {
  list: (locale: string) =>
    queryOptions({
      queryKey: queryKeys.feeds.list(),
      queryFn: async () => {
        const res = await feedAPI.list();
        return res.data;
      },
      // The cache keeps the server order; every reader gets the shared name
      // order for the current UI locale.
      select: (feeds: Feed[]) => sortByName(feeds, locale),
    }),
};

export function useFeeds() {
  const locale = usePreferencesStore((state) => state.locale);
  const options = useMemo(() => feedQueries.list(locale), [locale]);
  return useQuery(options);
}

export function useFeedLookup() {
  const { data: feeds = [], isLoading } = useFeeds();

  const feedMap = useMemo(() => new Map(feeds.map((f) => [f.id, f])), [feeds]);

  const getFeedById = useCallback(
    (feedId: number) => feedMap.get(feedId),
    [feedMap],
  );

  const getFeedsByGroup = useCallback(
    (groupId: number) => feeds.filter((f) => f.group_id === groupId),
    [feeds],
  );

  return { feeds, getFeedById, getFeedsByGroup, isLoading };
}

export function useUnreadCounts() {
  const { data: feeds = [] } = useFeeds();

  const getUnreadCount = useCallback(
    (feedId: number) => feeds.find((f) => f.id === feedId)?.unread_count ?? 0,
    [feeds],
  );

  const getGroupUnreadCount = useCallback(
    (groupId: number) =>
      feeds
        .filter((f) => f.group_id === groupId)
        .reduce((sum, f) => sum + (f.unread_count ?? 0), 0),
    [feeds],
  );

  const getTotalUnreadCount = useCallback(
    () => feeds.reduce((sum, f) => sum + (f.unread_count ?? 0), 0),
    [feeds],
  );

  return { getUnreadCount, getGroupUnreadCount, getTotalUnreadCount };
}

export function useCreateFeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (req: Parameters<typeof feedAPI.create>[0]) => {
      const res = await feedAPI.create(req);
      return res.data!;
    },
    onSuccess: (feed) => {
      qc.setQueryData(queryKeys.feeds.list(), (old: Feed[] | undefined) =>
        old ? [...old, feed] : [feed],
      );
      // The initial pull runs in the background after the create response;
      // item lists must wait for it. New feeds start at last_checked_at 0, and
      // any non-zero value already means the first pull happened.
      watchFeedPulls(qc, new Map([[feed.id, 0]]));
    },
  });
}

export function useUpdateFeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      id,
      ...data
    }: Parameters<typeof feedAPI.update>[1] & { id: number }) => {
      const res = await feedAPI.update(id, data);
      return res.data!;
    },
    onSuccess: (updated) => {
      qc.setQueryData(queryKeys.feeds.list(), (old: Feed[] | undefined) =>
        old?.map((f) => (f.id === updated.id ? updated : f)),
      );
    },
  });
}

export function useDeleteFeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      await feedAPI.delete(id);
      return id;
    },
    onSuccess: (id) => {
      qc.setQueryData(queryKeys.feeds.list(), (old: Feed[] | undefined) =>
        old?.filter((f) => f.id !== id),
      );
      qc.invalidateQueries({ queryKey: queryKeys.items.all });
      // Deleting a feed cascades to its filter rules on the backend.
      qc.invalidateQueries({ queryKey: queryKeys.rules.all });
    },
  });
}

export function useRefreshFeeds() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (feedIds?: number[]) => {
      // Read the pre-pull check times right before the request: the pulls run
      // in the background and can finish before the 202 reaches the client,
      // and a stale snapshot would make a periodic pull that ran since look
      // like this request's completion. A failed read must not block the
      // refresh itself, so fall back to whatever is cached.
      const feeds = await fetchFreshFeeds(qc).catch(
        () => qc.getQueryData<Feed[]>(queryKeys.feeds.list()) ?? [],
      );
      await feedAPI.refresh(feedIds ? { feed_ids: feedIds } : undefined);
      return refreshAllBaselines(feeds, feedIds);
    },
    onSuccess: (baselines) => {
      if (baselines.size === 0) {
        // No non-suspended feed (or the pre-read failed with an empty cache):
        // nothing to observe, but a successful refresh still reconciles lists.
        invalidateItemLists(qc);
        return;
      }
      watchFeedPulls(qc, baselines);
    },
  });
}

export function useMoveFeedsToGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      fromGroupId,
      toGroupId,
    }: {
      fromGroupId: number;
      toGroupId: number;
    }) => {
      const feeds = qc.getQueryData<Feed[]>(queryKeys.feeds.list()) ?? [];
      const toMove = feeds.filter((f) => f.group_id === fromGroupId);
      await Promise.all(
        toMove.map((f) => feedAPI.update(f.id, { group_id: toGroupId })),
      );
      return { fromGroupId, toGroupId };
    },
    onSuccess: ({ fromGroupId, toGroupId }) => {
      qc.setQueryData(queryKeys.feeds.list(), (old: Feed[] | undefined) =>
        old?.map((f) =>
          f.group_id === fromGroupId ? { ...f, group_id: toGroupId } : f,
        ),
      );
      // Group-scoped article lists were built from the old membership.
      qc.invalidateQueries({ queryKey: queryKeys.items.all });
    },
  });
}

// Batch move from feed management: one request per feed, so failures are
// reported per feed instead of failing the whole action (see lib/feed-move).
export function useBatchMoveFeeds() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ feeds, groupId }: { feeds: Feed[]; groupId: number }) =>
      moveFeeds(feeds, (feed) =>
        feedAPI.update(feed.id, { group_id: groupId }),
      ),
    onSuccess: ({ moved }, { groupId }) => {
      if (moved.length === 0) return;

      const movedIds = new Set(moved.map((feed) => feed.id));
      qc.setQueryData(queryKeys.feeds.list(), (old: Feed[] | undefined) =>
        old?.map((feed) =>
          movedIds.has(feed.id) ? { ...feed, group_id: groupId } : feed,
        ),
      );
      // Group-scoped article lists were built from the old membership.
      qc.invalidateQueries({ queryKey: queryKeys.items.all });
    },
  });
}
