-- Reader layout preference (#254): "side" or "center" as chosen inside the
-- reader. A closed set validated in the handler: NULL means the user never
-- chose, and clients fall back to the side drawer. No DEFAULT: NULL must stay
-- distinguishable from an explicit choice.
ALTER TABLE settings ADD COLUMN reader_layout TEXT;
