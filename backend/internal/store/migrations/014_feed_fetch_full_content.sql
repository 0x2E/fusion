-- Per-feed opt-in to fetch full article content for new items at pull time.
ALTER TABLE feeds ADD COLUMN fetch_full_content INTEGER NOT NULL DEFAULT 0;
