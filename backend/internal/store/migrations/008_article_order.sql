-- Article order preference (#182): "newest" or "oldest" as chosen on the
-- article list. A closed set validated in the handler: NULL means the user
-- never chose, and clients fall back to newest-first. No DEFAULT: NULL must
-- stay distinguishable from an explicit choice.
ALTER TABLE settings ADD COLUMN article_order TEXT;
