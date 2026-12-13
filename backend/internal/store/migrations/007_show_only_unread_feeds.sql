-- "Show only unread" sidebar filter (#278): when on, the sidebar hides feeds
-- with no unread articles and groups whose feeds are all read. Stored as 0/1
-- like the other booleans. No DEFAULT, for the same reason as
-- 005_auto_mark_read.sql: NULL must stay distinguishable from an explicit
-- choice (the client default is off).

ALTER TABLE settings ADD COLUMN show_only_unread_feeds INTEGER;
