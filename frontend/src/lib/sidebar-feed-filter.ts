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
 * Keeps the item the user is reading so it does not vanish under the cursor
 * once its last article is read; navigating elsewhere changes the selection
 * and drops it.
 */
function isKeptBySelection(feed: Feed, filter: SidebarFeedFilter): boolean {
  if (feed.id === filter.selectedFeedId) {
    return true;
  }

  // A group selection is always a real group id (`parsePositiveIntegerParam`
  // rejects 0), so ungrouped feeds cannot match the "no group selected" null.
  return (
    filter.selectedGroupId !== null &&
    feed.group_id === filter.selectedGroupId
  );
}

export function visibleSidebarFeeds(
  feeds: Feed[],
  filter: SidebarFeedFilter,
): Feed[] {
  if (!filter.onlyUnread) {
    return feeds;
  }

  return feeds.filter(
    (feed) => feed.unread_count > 0 || isKeptBySelection(feed, filter),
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
