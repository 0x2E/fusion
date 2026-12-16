-- Bookmark identity treats an empty link as "match by item_id only", so
-- several linkless bookmarks must be able to coexist. Rebuild bookmarks to
-- make link nullable while keeping it UNIQUE, converting existing '' links to
-- NULL. SQLite allows multiple NULLs in a UNIQUE column.
--
-- applyMigration runs inside a transaction with foreign_keys enabled, so the
-- usual PRAGMA foreign_keys=OFF rebuild is unavailable. No table or trigger
-- references bookmarks (only bookmarks itself has outgoing FKs to items and
-- feeds), so dropping and recreating the child table is safe; the indexes that
-- belong to the old table are recreated below with their original definitions.
CREATE TABLE bookmarks_new (
	id         INTEGER PRIMARY KEY,
	item_id    INTEGER REFERENCES items(id) ON UPDATE CASCADE ON DELETE SET NULL,
	link       TEXT UNIQUE,
	title      TEXT DEFAULT '',
	content    TEXT DEFAULT '',
	pub_date   INTEGER DEFAULT 0,
	feed_name  TEXT DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT (unixepoch()),
	feed_id    INTEGER REFERENCES feeds(id) ON UPDATE CASCADE ON DELETE SET NULL
);

INSERT INTO bookmarks_new (
	id, item_id, link, title, content, pub_date, feed_name, created_at, feed_id
)
SELECT
	id, item_id, NULLIF(link, ''), title, content, pub_date, feed_name, created_at, feed_id
FROM bookmarks;

DROP TABLE bookmarks;

ALTER TABLE bookmarks_new RENAME TO bookmarks;

CREATE INDEX IF NOT EXISTS idx_bookmarks_created_at ON bookmarks(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_bookmarks_feed_id ON bookmarks(feed_id);
CREATE INDEX IF NOT EXISTS idx_bookmarks_item_id ON bookmarks(item_id);
