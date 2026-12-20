export function parsePositiveIntegerParam(value: unknown): number | null {
  if (typeof value === "number") {
    if (!Number.isSafeInteger(value) || value <= 0) {
      return null;
    }

    return value;
  }

  if (typeof value !== "string") {
    return null;
  }

  if (!/^[1-9]\d*$/.test(value)) {
    return null;
  }

  const parsed = Number.parseInt(value, 10);
  return Number.isSafeInteger(parsed) ? parsed : null;
}

// Synthetic article ids are negative: an orphan bookmark (its item was
// deleted) has no item id, so the starred view lists it as `-bookmark.id`
// (see useStarredItems). The `article` search param must carry those ids too.
export function parseNonZeroIntegerParam(value: unknown): number | null {
  if (typeof value === "number") {
    if (!Number.isSafeInteger(value) || value === 0) {
      return null;
    }

    return value;
  }

  if (typeof value !== "string") {
    return null;
  }

  if (!/^-?[1-9]\d*$/.test(value)) {
    return null;
  }

  const parsed = Number.parseInt(value, 10);
  return Number.isSafeInteger(parsed) ? parsed : null;
}
