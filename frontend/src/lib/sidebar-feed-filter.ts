import type { Feed } from "@/lib/api";

/**
 * What the sidebar feed list shows. `onlyUnread` is the "show only feeds with
 * unread articles" preference; the selection comes from the URL.
 */
export interface SidebarFeedFilter {
  onlyUnread: boolean;
  selectedFeedId: number | null;
  selectedGroupId: number | null;
}

/**
 * Keeps the feed the user is reading so it does not vanish under the cursor
 * once its last article is read; navigating elsewhere changes the selection
 * and drops it. A selected group keeps only its own row visible (see
 * isSidebarGroupVisible): the feeds inside it are filtered like any others.
 */
export function visibleSidebarFeeds(
  feeds: Feed[],
  filter: SidebarFeedFilter,
): Feed[] {
  if (!filter.onlyUnread) {
    return feeds;
  }

  return feeds.filter(
    (feed) => feed.unread_count > 0 || feed.id === filter.selectedFeedId,
  );
}

export function isSidebarGroupVisible(
  groupId: number,
  feeds: Feed[],
  filter: SidebarFeedFilter,
): boolean {
  if (!filter.onlyUnread || groupId === filter.selectedGroupId) {
    return true;
  }

  return visibleSidebarFeeds(feeds, filter).length > 0;
}
