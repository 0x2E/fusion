// Shared name order for every list of groups and feeds (sidebar, feed
// management, search, pickers). Keeping the policy here, and applying it in
// the data layer, is what makes those views agree with each other.
const collatorOptions: Intl.CollatorOptions = {
  // Compare digit runs by value: "2 News" before "10 Misc".
  numeric: true,
  // Case and accents alone do not reorder names.
  sensitivity: "base",
};

export function sortByName<T extends { name: string }>(
  items: readonly T[],
  locale: string,
): T[] {
  const collator = new Intl.Collator(locale, collatorOptions);
  return [...items].sort((a, b) => collator.compare(a.name, b.name));
}
