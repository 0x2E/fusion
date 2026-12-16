-- New installs default auto mark-read to "open" (the client constant), but an
-- existing user who never chose a value (NULL, previously shown as "off") must
-- not have their reading behavior change on upgrade. Pin "off" for databases
-- that already hold feeds; a database without feeds is treated as a new
-- install and keeps NULL. Explicit choices are left untouched.
INSERT INTO settings (id, auto_mark_read)
SELECT 1, 'off'
WHERE EXISTS (SELECT 1 FROM feeds)
ON CONFLICT(id) DO UPDATE SET auto_mark_read = COALESCE(settings.auto_mark_read, 'off');
