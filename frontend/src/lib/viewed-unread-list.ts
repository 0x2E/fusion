import type { NormalizedItemFilters } from "@/queries/keys";

/**
 * The unread item list currently on screen, if any.
 *
 * A viewed unread list is never refetched by the post-pull refresh: a refetch
 * replaces the cached pages and drops the pinned rows that keep just-read
 * articles grayed for undo (see `store/article-pins.ts`). The list is only
 * marked stale, so it refreshes the next time it is mounted.
 *
 * This is temporary view state for that single exception; delete it together
 * with the pin mechanism when the undo cache is redesigned.
 */
export interface ViewedUnreadList {
  feedId: number | null;
  groupId: number | null;
}

let viewed: ViewedUnreadList | null = null;

export function setViewedUnreadList(list: ViewedUnreadList | null): void {
  viewed = list;
}

export function getViewedUnreadList(): ViewedUnreadList | null {
  return viewed;
}

/** Whether an items query key identifies the unread list `viewed` names. */
export function isViewedUnreadListQuery(
  queryKey: readonly unknown[],
  viewed: ViewedUnreadList | null,
): boolean {
  if (viewed === null) return false;
  if (queryKey[0] !== "items" || queryKey[1] !== "list") return false;

  const filters = queryKey[2] as Partial<NormalizedItemFilters> | undefined;
  if (filters?.unread !== true) return false;

  return (
    (filters.feedId ?? null) === viewed.feedId &&
    (filters.groupId ?? null) === viewed.groupId
  );
}
