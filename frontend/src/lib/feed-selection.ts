// Selection state for batch actions on the feed management page. The page
// keeps a set of feed ids; these helpers keep the set math out of the UI.

export function toggleFeedSelection(
  selection: ReadonlySet<number>,
  feedId: number,
): Set<number> {
  const next = new Set(selection);
  if (next.has(feedId)) {
    next.delete(feedId);
  } else {
    next.add(feedId);
  }
  return next;
}

export function setFeedsSelected(
  selection: ReadonlySet<number>,
  feedIds: readonly number[],
  selected: boolean,
): Set<number> {
  const next = new Set(selection);
  for (const feedId of feedIds) {
    if (selected) {
      next.add(feedId);
    } else {
      next.delete(feedId);
    }
  }
  return next;
}

export type GroupSelectionStatus = "none" | "partial" | "all";

export function getGroupSelectionStatus(
  selection: ReadonlySet<number>,
  feedIds: readonly number[],
): GroupSelectionStatus {
  if (feedIds.length === 0) {
    return "none";
  }
  const selectedCount = feedIds.filter((feedId) => selection.has(feedId)).length;
  if (selectedCount === 0) {
    return "none";
  }
  return selectedCount === feedIds.length ? "all" : "partial";
}

// A selection only ever applies to what the user can see: after the search or
// status filter changes, feeds that dropped out must not be moved silently.
// Returning the same set when nothing changed keeps the React effect that calls
// this from re-rendering in a loop.
export function pruneSelection(
  selection: Set<number>,
  visibleIds: ReadonlySet<number>,
): Set<number> {
  const stale = [...selection].filter((feedId) => !visibleIds.has(feedId));
  if (stale.length === 0) {
    return selection;
  }
  const next = new Set(selection);
  for (const feedId of stale) {
    next.delete(feedId);
  }
  return next;
}
