-- Title-based filter rules (#189). A rule is scoped to all feeds (both ids
-- NULL), one group, or one feed. The CHECK enforces "at most one" so a rule can
-- never be half-scoped; SQLite treats a CHECK as satisfied when it evaluates to
-- NULL, hence the IS NULL form rather than a comparison.
--
-- mode/action are closed sets and validated in the handler (the only write
-- path), following the settings precedent in migration 004: SQLite cannot
-- ALTER a CHECK in place, so product changes would otherwise force a table
-- rebuild. The pattern is validated and compiled by internal/filter on every
-- use.

CREATE TABLE IF NOT EXISTS filter_rules (
	id         INTEGER PRIMARY KEY,
	feed_id    INTEGER REFERENCES feeds(id) ON UPDATE CASCADE ON DELETE CASCADE,
	group_id   INTEGER REFERENCES groups(id) ON UPDATE CASCADE ON DELETE CASCADE,
	mode       TEXT NOT NULL,
	pattern    TEXT NOT NULL,
	action     TEXT NOT NULL,
	created_at INTEGER NOT NULL DEFAULT (unixepoch()),
	updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
	CHECK (feed_id IS NULL OR group_id IS NULL)
);

CREATE INDEX IF NOT EXISTS idx_filter_rules_feed_id ON filter_rules(feed_id);
CREATE INDEX IF NOT EXISTS idx_filter_rules_group_id ON filter_rules(group_id);

-- Rule preview and apply probe bookmarks per item ("already bookmarked?"),
-- which would otherwise scan the whole bookmarks table per item row. The index
-- also backs the ON DELETE SET NULL cascade of bookmarks.item_id.
CREATE INDEX IF NOT EXISTS idx_bookmarks_item_id ON bookmarks(item_id);
