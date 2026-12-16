-- Header "mark as read" button mode: "loaded" marks only articles already
-- fetched into the list, "all" marks every unread article in the current view.
-- A closed set validated in the handler: NULL means the user never chose, and
-- clients fall back to the loaded-only behavior. No DEFAULT: NULL must stay
-- distinguishable from an explicit choice.
ALTER TABLE settings ADD COLUMN mark_read_mode TEXT;
