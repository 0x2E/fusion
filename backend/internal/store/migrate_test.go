package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrate(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	// Verify all expected tables exist
	tables := []string{"groups", "feeds", "feed_fetch_state", "items", "bookmarks", "settings", "schema_migrations", "items_fts"}
	for _, table := range tables {
		var count int
		query := "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=:table"
		err := store.db.QueryRow(query, sql.Named("table", table)).Scan(&count)
		if err != nil {
			t.Errorf("failed to check table %s: %v", table, err)
			continue
		}
		if count != 1 {
			t.Errorf("expected table %s to exist, but it doesn't", table)
		}
	}
}

func TestMigrateIdempotent(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	// Get initial migration count
	var initialCount int
	err := store.db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&initialCount)
	if err != nil {
		t.Fatalf("failed to query initial migration count: %v", err)
	}

	// Run migrate again
	if err := store.migrate(); err != nil {
		t.Fatalf("second migrate() call failed: %v", err)
	}

	// Verify count hasn't changed
	var finalCount int
	err = store.db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&finalCount)
	if err != nil {
		t.Fatalf("failed to query final migration count: %v", err)
	}

	if finalCount != initialCount {
		t.Errorf("migrations were re-applied: initial=%d, final=%d", initialCount, finalCount)
	}
}

func TestMigrateLegacySchema(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	createLegacyDBFixture(t, dbPath)

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("New() failed for legacy schema: %v", err)
	}
	defer closeStore(t, store)

	backupFiles, err := filepath.Glob(dbPath + ".bak.*")
	if err != nil {
		t.Fatalf("glob backup files failed: %v", err)
	}
	if len(backupFiles) == 0 {
		t.Fatal("expected backup file to be created before legacy migration")
	}

	var versionCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 1`).Scan(&versionCount)
	if err != nil {
		t.Fatalf("query schema version failed: %v", err)
	}
	if versionCount != 1 {
		t.Fatalf("expected baseline migration version to be recorded once, got %d", versionCount)
	}

	var group1Name string
	err = store.db.QueryRow(`SELECT name FROM groups WHERE id = 1`).Scan(&group1Name)
	if err != nil {
		t.Fatalf("query default group failed: %v", err)
	}
	if group1Name != "Legacy Default" {
		t.Errorf("expected default group name migrated from legacy, got %q", group1Name)
	}

	var feedCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM feeds`).Scan(&feedCount)
	if err != nil {
		t.Fatalf("count feeds failed: %v", err)
	}
	if feedCount != 3 {
		t.Fatalf("expected 3 active deduplicated feeds, got %d", feedCount)
	}

	var (
		feed1GroupID          int64
		feed1Suspended        int
		feed1Proxy            string
		feed1SiteURL          string
		feed1LastSuccess      int64
		feed1ConsecutiveFails int64
		feed1LastErrorAt      int64
		feed1LastError        string
	)
	err = store.db.QueryRow(`
		SELECT group_id, suspended, proxy, site_url
		FROM feeds
		WHERE link = 'https://legacy.example/feed-a.xml'
	`).Scan(&feed1GroupID, &feed1Suspended, &feed1Proxy, &feed1SiteURL)
	if err != nil {
		t.Fatalf("query migrated feed failed: %v", err)
	}

	err = store.db.QueryRow(`
		SELECT last_success_at, consecutive_failures, last_error_at, last_error
		FROM feed_fetch_state
		WHERE feed_id = (SELECT id FROM feeds WHERE link = 'https://legacy.example/feed-a.xml')
	`).Scan(&feed1LastSuccess, &feed1ConsecutiveFails, &feed1LastErrorAt, &feed1LastError)
	if err != nil {
		t.Fatalf("query migrated feed state failed: %v", err)
	}

	if feed1GroupID != 2 {
		t.Errorf("expected feed-a group_id=2, got %d", feed1GroupID)
	}
	if feed1ConsecutiveFails != 3 {
		t.Errorf("expected consecutive_failures=3, got %d", feed1ConsecutiveFails)
	}
	if feed1Suspended != 1 {
		t.Errorf("expected suspended=1, got %d", feed1Suspended)
	}
	if feed1Proxy != "http://127.0.0.1:8080" {
		t.Errorf("expected proxy migrated, got %q", feed1Proxy)
	}
	if feed1SiteURL != "" {
		t.Errorf("expected empty site_url default, got %q", feed1SiteURL)
	}
	if feed1LastSuccess == 0 {
		t.Error("expected last_success_at to be converted to unix timestamp")
	}
	if feed1LastErrorAt != 0 {
		t.Errorf("expected last_error_at default to 0, got %d", feed1LastErrorAt)
	}
	if feed1LastError != "timeout" {
		t.Errorf("expected last_error='timeout', got %q", feed1LastError)
	}

	var orphanGroupID int64
	err = store.db.QueryRow(`SELECT group_id FROM feeds WHERE link = 'https://legacy.example/feed-b.xml'`).Scan(&orphanGroupID)
	if err != nil {
		t.Fatalf("query orphan feed failed: %v", err)
	}
	if orphanGroupID != 1 {
		t.Errorf("expected orphan feed moved to default group 1, got %d", orphanGroupID)
	}

	var dedupGroupID int64
	err = store.db.QueryRow(`SELECT group_id FROM feeds WHERE link = 'https://legacy.example/feed-c.xml'`).Scan(&dedupGroupID)
	if err != nil {
		t.Fatalf("query dedup-group feed failed: %v", err)
	}
	if dedupGroupID != 2 {
		t.Errorf("expected feed-c mapped to canonical group 2, got %d", dedupGroupID)
	}

	var itemCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&itemCount)
	if err != nil {
		t.Fatalf("count items failed: %v", err)
	}
	if itemCount != 6 {
		t.Fatalf("expected 6 active deduplicated items, got %d", itemCount)
	}

	var remappedFeedID int64
	err = store.db.QueryRow(`SELECT feed_id FROM items WHERE guid = 'guid-a3'`).Scan(&remappedFeedID)
	if err != nil {
		t.Fatalf("query remapped item failed: %v", err)
	}
	if remappedFeedID != 1 {
		t.Errorf("expected guid-a3 remapped to canonical feed 1, got %d", remappedFeedID)
	}

	var generatedGUID string
	err = store.db.QueryRow(`SELECT guid FROM items WHERE id = 9`).Scan(&generatedGUID)
	if err != nil {
		t.Fatalf("query generated guid item failed: %v", err)
	}
	if generatedGUID != "legacy-item-9" {
		t.Errorf("expected generated guid legacy-item-9, got %q", generatedGUID)
	}

	var bookmarkCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM bookmarks`).Scan(&bookmarkCount)
	if err != nil {
		t.Fatalf("count bookmarks failed: %v", err)
	}
	if bookmarkCount != 3 {
		t.Fatalf("expected 3 bookmarks migrated from item bookmark flag, got %d", bookmarkCount)
	}

	var ftsCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM items_fts`).Scan(&ftsCount)
	if err != nil {
		t.Fatalf("count items_fts failed: %v", err)
	}
	if ftsCount != itemCount {
		t.Errorf("expected items_fts count=%d, got %d", itemCount, ftsCount)
	}
}

func TestMigrateLegacySchemaDespiteExistingMigrationRecord(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy_with_marker.db")
	createLegacyDBFixture(t, dbPath)

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db failed: %v", err)
	}
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at INTEGER NOT NULL DEFAULT (unixepoch())
		);
		INSERT OR IGNORE INTO schema_migrations (version) VALUES (999);
	`); err != nil {
		_ = db.Close()
		t.Fatalf("seed schema_migrations marker failed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy db failed: %v", err)
	}

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("New() failed for legacy schema with existing migration record: %v", err)
	}
	defer closeStore(t, store)

	var deletedAtColumnCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('groups') WHERE name = 'deleted_at'`).Scan(&deletedAtColumnCount)
	if err != nil {
		t.Fatalf("check groups.deleted_at column failed: %v", err)
	}
	if deletedAtColumnCount != 0 {
		t.Fatalf("expected migrated groups schema without deleted_at, got count=%d", deletedAtColumnCount)
	}

	var versionCount int
	err = store.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 1`).Scan(&versionCount)
	if err != nil {
		t.Fatalf("query baseline migration version failed: %v", err)
	}
	if versionCount != 1 {
		t.Fatalf("expected baseline migration version recorded once, got %d", versionCount)
	}
}

func createLegacyDBFixture(t *testing.T, dbPath string) {
	t.Helper()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db failed: %v", err)
	}
	defer db.Close()

	legacySchema := `
		CREATE TABLE groups (
			id INTEGER PRIMARY KEY,
			created_at TEXT,
			updated_at TEXT,
			deleted_at INTEGER,
			name TEXT NOT NULL
		);
		CREATE UNIQUE INDEX idx_name ON groups(deleted_at, name);

		CREATE TABLE feeds (
			id INTEGER PRIMARY KEY,
			created_at TEXT,
			updated_at TEXT,
			deleted_at INTEGER,
			name TEXT NOT NULL,
			link TEXT NOT NULL,
			last_build TEXT,
			failure TEXT DEFAULT '',
			consecutive_failures INTEGER DEFAULT 0,
			suspended INTEGER DEFAULT 0,
			req_proxy TEXT,
			group_id INTEGER
		);
		CREATE UNIQUE INDEX idx_link ON feeds(deleted_at, link);

		CREATE TABLE items (
			id INTEGER PRIMARY KEY,
			created_at TEXT,
			updated_at TEXT,
			deleted_at INTEGER,
			title TEXT,
			guid TEXT,
			link TEXT,
			content TEXT,
			pub_date TEXT,
			unread INTEGER DEFAULT 1,
			bookmark INTEGER DEFAULT 0,
			feed_id INTEGER
		);
		CREATE UNIQUE INDEX idx_guid ON items(deleted_at, guid, feed_id);
	`
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatalf("create legacy schema failed: %v", err)
	}

	seedData := `
		INSERT INTO groups (id, created_at, updated_at, deleted_at, name) VALUES
			(1, '2024-01-01 00:00:00', '2024-01-02 00:00:00', NULL, 'Legacy Default'),
			(2, '2024-01-03 00:00:00', '2024-01-04 00:00:00', NULL, 'Tech'),
			(3, '2024-01-03 00:00:00', '2024-01-04 00:00:00', 1704500000, 'Archived'),
			(4, '2024-01-03 00:00:00', '2024-01-04 00:00:00', NULL, 'Tech');

		INSERT INTO feeds (id, created_at, updated_at, deleted_at, name, link, last_build, failure, consecutive_failures, suspended, req_proxy, group_id) VALUES
			(1, '2024-02-01 00:00:00', '2024-02-02 00:00:00', NULL, 'Feed A', 'https://legacy.example/feed-a.xml', '2024-02-03 00:00:00', 'timeout', 3, 1, 'http://127.0.0.1:8080', 2),
			(2, '2024-02-01 00:00:00', '2024-02-02 00:00:00', NULL, 'Feed B', 'https://legacy.example/feed-b.xml', NULL, '', 0, 0, NULL, 999),
			(3, '2024-02-01 00:00:00', '2024-02-02 00:00:00', 1707000000, 'Deleted Feed', 'https://legacy.example/feed-deleted.xml', NULL, '', 0, 0, NULL, 2),
			(4, '2024-02-01 00:00:00', '2024-02-02 00:00:00', NULL, 'Feed A Duplicate', 'https://legacy.example/feed-a.xml', NULL, '', 0, 0, NULL, 2),
			(5, '2024-02-01 00:00:00', '2024-02-02 00:00:00', NULL, 'Feed C', 'https://legacy.example/feed-c.xml', NULL, '', 0, 0, NULL, 4);

		INSERT INTO items (id, created_at, updated_at, deleted_at, title, guid, link, content, pub_date, unread, bookmark, feed_id) VALUES
			(1, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item A1', 'guid-a1', 'https://legacy.example/a1', 'A1 content', '2024-03-01 10:00:00', 1, 1, 1),
			(2, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item A2', 'guid-a2', 'https://legacy.example/a2', 'A2 content', '2024-03-01 11:00:00', 0, 0, 1),
			(3, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item A1 Dup', 'guid-a1', 'https://legacy.example/a1-dup', 'A1 dup content', '2024-03-01 12:00:00', 1, 1, 1),
			(4, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item B1', 'guid-b1', 'https://legacy.example/b1', 'B1 content', '2024-03-01 13:00:00', 1, 1, 2),
			(5, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item Deleted Feed', 'guid-x1', 'https://legacy.example/x1', 'X1 content', '2024-03-01 14:00:00', 1, 1, 3),
			(6, '2024-03-01 00:00:00', '2024-03-01 00:00:00', 1708000000, 'Item Soft Deleted', 'guid-d1', 'https://legacy.example/d1', 'D1 content', '2024-03-01 15:00:00', 1, 1, 1),
			(7, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item From Duplicate Feed', 'guid-a3', 'https://legacy.example/a3', 'A3 content', '2024-03-01 16:00:00', 1, 1, 4),
			(8, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item C1', 'guid-c1', 'https://legacy.example/c1', 'C1 content', '2024-03-01 17:00:00', 1, 0, 5),
			(9, '2024-03-01 00:00:00', '2024-03-01 00:00:00', NULL, 'Item Missing Guid', NULL, 'https://legacy.example/missing-guid', 'Missing guid content', '2024-03-01 18:00:00', 1, 0, 2);
	`
	if _, err := db.Exec(seedData); err != nil {
		t.Fatalf("seed legacy data failed: %v", err)
	}
}

func applyMigrationsBefore(t *testing.T, db *sql.DB, maxVersion int) {
	t.Helper()

	if _, err := db.Exec(`
		CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at INTEGER NOT NULL DEFAULT (unixepoch())
		)
	`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}

	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		version, err := extractVersion(entry.Name())
		if err != nil {
			t.Fatalf("parse migration %s: %v", entry.Name(), err)
		}
		if version > maxVersion {
			continue
		}
		content, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			t.Fatalf("read migration %s: %v", entry.Name(), err)
		}
		if _, err := db.Exec(string(content)); err != nil {
			t.Fatalf("apply migration %s: %v", entry.Name(), err)
		}
		if _, err := db.Exec(
			"INSERT INTO schema_migrations (version) VALUES (:version)",
			sql.Named("version", version),
		); err != nil {
			t.Fatalf("record migration %d: %v", version, err)
		}
	}
}

func triggerNames(t *testing.T, db *sql.DB) []string {
	t.Helper()

	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'trigger' ORDER BY name`)
	if err != nil {
		t.Fatalf("list triggers: %v", err)
	}
	defer rows.Close()

	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan trigger: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate triggers: %v", err)
	}
	return names
}

func TestMigrate012RebuildsBookmarksPreservingData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pre012.db")
	pre, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open pre-012 db: %v", err)
	}
	applyMigrationsBefore(t, pre, 11)

	seed := `
		INSERT INTO feeds (id, group_id, name, link, site_url) VALUES
			(3, 1, 'Feed One', 'https://example.com/feed1.xml', ''),
			(4, 1, 'Feed Two', 'https://example.com/feed2.xml', '');

		INSERT INTO items (id, feed_id, guid, title, link, content, pub_date) VALUES
			(10, 3, 'g1', 'Shared', 'https://example.com/shared', 'c1', 100),
			(11, 4, 'g2', 'No link', '', 'c2', 200),
			(12, 4, 'g3', 'Other', 'https://example.com/other', 'c3', 300);

		INSERT INTO bookmarks (id, item_id, link, title, content, pub_date, feed_name, created_at, feed_id) VALUES
			(5, 10, 'https://example.com/shared', 'Shared', 'c1', 100, 'Feed One', 111, 3),
			(7, NULL, 'https://example.com/orphan', 'Orphan', 'co', 0, 'Old Feed', 222, NULL),
			(9, 11, '', 'No link', 'c2', 200, 'Feed Two', 333, 4);
	`
	if _, err := pre.Exec(seed); err != nil {
		t.Fatalf("seed pre-012 data: %v", err)
	}
	triggersBefore := triggerNames(t, pre)
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-012 db: %v", err)
	}

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("New() migrating pre-012 db: %v", err)
	}
	defer closeStore(t, store)

	var applied012 bool
	if err := store.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = 12)`).Scan(&applied012); err != nil {
		t.Fatalf("query migration 012: %v", err)
	}
	if !applied012 {
		t.Fatal("expected migration 012 to be applied")
	}

	// Columns and nullability match the original layout with a nullable link.
	infoRows, err := store.db.Query(`PRAGMA table_info(bookmarks)`)
	if err != nil {
		t.Fatalf("table_info(bookmarks): %v", err)
	}
	type columnInfo struct {
		name    string
		notNull int
	}
	columns := []columnInfo{}
	for infoRows.Next() {
		var cid, pk int
		var name, colType string
		var notNull int
		var dflt any
		if err := infoRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info: %v", err)
		}
		columns = append(columns, columnInfo{name: name, notNull: notNull})
	}
	if err := infoRows.Close(); err != nil {
		t.Fatalf("close table_info: %v", err)
	}
	wantColumns := []string{"id", "item_id", "link", "title", "content", "pub_date", "feed_name", "created_at", "feed_id"}
	if len(columns) != len(wantColumns) {
		t.Fatalf("bookmarks columns = %+v, want %v", columns, wantColumns)
	}
	for i, want := range wantColumns {
		if columns[i].name != want {
			t.Errorf("bookmarks column %d = %q, want %q", i, columns[i].name, want)
		}
		if want == "link" && columns[i].notNull != 0 {
			t.Error("bookmarks.link must be nullable after migration 012")
		}
	}

	// Foreign keys keep their tables and actions.
	fkRows, err := store.db.Query(`PRAGMA foreign_key_list(bookmarks)`)
	if err != nil {
		t.Fatalf("foreign_key_list(bookmarks): %v", err)
	}
	type fkInfo struct {
		table, from, onUpdate, onDelete string
	}
	fks := map[string]fkInfo{}
	for fkRows.Next() {
		var id, seq int
		var table, from, to, onUpdate, onDelete, match string
		if err := fkRows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			t.Fatalf("scan foreign_key_list: %v", err)
		}
		fks[from] = fkInfo{table: table, from: from, onUpdate: onUpdate, onDelete: onDelete}
	}
	if err := fkRows.Close(); err != nil {
		t.Fatalf("close foreign_key_list: %v", err)
	}
	for from, wantTable := range map[string]string{"item_id": "items", "feed_id": "feeds"} {
		fk, ok := fks[from]
		if !ok {
			t.Fatalf("missing foreign key on %s: %+v", from, fks)
		}
		if fk.table != wantTable || fk.onUpdate != "CASCADE" || fk.onDelete != "SET NULL" {
			t.Errorf("foreign key %s = %+v", from, fk)
		}
	}

	// Indexes are preserved, including UNIQUE on link and created_at DESC.
	indexRows, err := store.db.Query(`PRAGMA index_list(bookmarks)`)
	if err != nil {
		t.Fatalf("index_list(bookmarks): %v", err)
	}
	indexUnique := map[string]int{}
	indexNames := []string{}
	for indexRows.Next() {
		var seq, unique, partial int
		var name, origin string
		if err := indexRows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan index_list: %v", err)
		}
		indexUnique[name] = unique
		indexNames = append(indexNames, name)
	}
	if err := indexRows.Close(); err != nil {
		t.Fatalf("close index_list: %v", err)
	}
	for _, want := range []string{"idx_bookmarks_created_at", "idx_bookmarks_feed_id", "idx_bookmarks_item_id"} {
		if _, ok := indexUnique[want]; !ok {
			t.Errorf("missing index %s in %v", want, indexNames)
		}
	}
	foundUniqueLink := false
	for name, unique := range indexUnique {
		if unique == 0 {
			continue
		}
		cols, err := store.db.Query(`SELECT name FROM pragma_index_info(:index)`, sql.Named("index", name))
		if err != nil {
			t.Fatalf("index_info(%s): %v", name, err)
		}
		indexColumns := []string{}
		for cols.Next() {
			var col string
			if err := cols.Scan(&col); err != nil {
				t.Fatalf("scan index_info: %v", err)
			}
			indexColumns = append(indexColumns, col)
		}
		cols.Close()
		if len(indexColumns) == 1 && indexColumns[0] == "link" {
			foundUniqueLink = true
		}
	}
	if !foundUniqueLink {
		t.Fatalf("expected a UNIQUE link index, got indexes %v", indexNames)
	}
	var createdIndexSQL string
	if err := store.db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_bookmarks_created_at'`).Scan(&createdIndexSQL); err != nil {
		t.Fatalf("query created_at index sql: %v", err)
	}
	if !strings.Contains(strings.ToUpper(createdIndexSQL), "CREATED_AT DESC") {
		t.Errorf("idx_bookmarks_created_at lost DESC order: %q", createdIndexSQL)
	}

	// All triggers survive the rebuild.
	triggersAfter := triggerNames(t, store.db)
	if len(triggersAfter) != len(triggersBefore) {
		t.Fatalf("triggers after migration = %v, want %v", triggersAfter, triggersBefore)
	}
	for i := range triggersBefore {
		if triggersAfter[i] != triggersBefore[i] {
			t.Fatalf("triggers after migration = %v, want %v", triggersAfter, triggersBefore)
		}
	}

	// Every row and id is preserved and '' links became NULL.
	rowRows, err := store.db.Query(`
		SELECT id, item_id, link, title, content, pub_date, feed_name, created_at, feed_id
		FROM bookmarks
		ORDER BY id
	`)
	if err != nil {
		t.Fatalf("query bookmarks after migration: %v", err)
	}
	type bookmarkRow struct {
		id                 int64
		itemID, feedID     sql.NullInt64
		link               sql.NullString
		title              string
		content            string
		pubDate, createdAt int64
		feedName           string
	}
	rows := []bookmarkRow{}
	for rowRows.Next() {
		var row bookmarkRow
		if err := rowRows.Scan(&row.id, &row.itemID, &row.link, &row.title, &row.content, &row.pubDate, &row.feedName, &row.createdAt, &row.feedID); err != nil {
			t.Fatalf("scan bookmark row: %v", err)
		}
		rows = append(rows, row)
	}
	if err := rowRows.Close(); err != nil {
		t.Fatalf("close bookmark rows: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 bookmarks after migration, got %d", len(rows))
	}
	if rows[0].id != 5 || !rows[0].link.Valid || rows[0].link.String != "https://example.com/shared" || rows[0].itemID.Int64 != 10 || rows[0].feedID.Int64 != 3 || rows[0].title != "Shared" || rows[0].createdAt != 111 {
		t.Errorf("bookmark id 5 not preserved: %+v", rows[0])
	}
	if rows[1].id != 7 || !rows[1].link.Valid || rows[1].link.String != "https://example.com/orphan" || rows[1].itemID.Valid || rows[1].feedID.Valid || rows[1].createdAt != 222 {
		t.Errorf("orphan bookmark id 7 not preserved: %+v", rows[1])
	}
	if rows[2].id != 9 || rows[2].link.Valid || rows[2].itemID.Int64 != 11 || rows[2].feedID.Int64 != 4 || rows[2].title != "No link" || rows[2].createdAt != 333 {
		t.Errorf("empty-link bookmark id 9 not converted to NULL: %+v", rows[2])
	}

	// Multiple NULL links are allowed while duplicate non-empty links still
	// hit the UNIQUE constraint.
	result, err := store.db.Exec(`INSERT INTO bookmarks (item_id, feed_id, link, title) VALUES (12, 4, NULL, 'Second linkless')`)
	if err != nil {
		t.Fatalf("insert second NULL-link bookmark: %v", err)
	}
	secondID, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("second bookmark id: %v", err)
	}
	if _, err := store.db.Exec(`INSERT INTO bookmarks (link, title) VALUES ('https://example.com/shared', 'Duplicate')`); err == nil {
		t.Fatal("expected duplicate non-empty link to violate UNIQUE after migration")
	}

	// Preserved FK actions still fire.
	if _, err := store.db.Exec(`UPDATE items SET id = 112 WHERE id = 12`); err != nil {
		t.Fatalf("update item id: %v", err)
	}
	var movedItemID sql.NullInt64
	if err := store.db.QueryRow(`SELECT item_id FROM bookmarks WHERE id = :id`, sql.Named("id", secondID)).Scan(&movedItemID); err != nil {
		t.Fatalf("query moved bookmark: %v", err)
	}
	if !movedItemID.Valid || movedItemID.Int64 != 112 {
		t.Fatalf("expected bookmark item_id to cascade to 112, got %+v", movedItemID)
	}

	if _, err := store.db.Exec(`DELETE FROM items WHERE id = 10`); err != nil {
		t.Fatalf("delete item 10: %v", err)
	}
	var itemIDAfterDelete, feedIDAfterDelete sql.NullInt64
	if err := store.db.QueryRow(`SELECT item_id, feed_id FROM bookmarks WHERE id = 5`).Scan(&itemIDAfterDelete, &feedIDAfterDelete); err != nil {
		t.Fatalf("query bookmark id 5 after item delete: %v", err)
	}
	if itemIDAfterDelete.Valid || !feedIDAfterDelete.Valid || feedIDAfterDelete.Int64 != 3 {
		t.Fatalf("expected item_id NULL and feed_id 3 after item delete, got item=%+v feed=%+v", itemIDAfterDelete, feedIDAfterDelete)
	}
	if _, err := store.db.Exec(`DELETE FROM feeds WHERE id = 3`); err != nil {
		t.Fatalf("delete feed 3: %v", err)
	}
	if err := store.db.QueryRow(`SELECT feed_id FROM bookmarks WHERE id = 5`).Scan(&feedIDAfterDelete); err != nil {
		t.Fatalf("query bookmark id 5 after feed delete: %v", err)
	}
	if feedIDAfterDelete.Valid {
		t.Fatalf("expected feed_id NULL after feed delete, got %+v", feedIDAfterDelete)
	}

	var fkViolations int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&fkViolations); err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	if fkViolations != 0 {
		t.Fatalf("expected no foreign key violations, got %d", fkViolations)
	}
}

func TestMigrate013PinsAutoMarkReadForExistingInstalls(t *testing.T) {
	cases := []struct {
		name string
		seed string
		want sql.NullString
	}{
		{
			name: "existing install without a choice is pinned to off",
			seed: `INSERT INTO feeds (id, group_id, name, link, site_url) VALUES (3, 1, 'F', 'https://example.com/f.xml', '');`,
			want: sql.NullString{String: "off", Valid: true},
		},
		{
			name: "existing settings row with null keeps other values and gets off",
			seed: `INSERT INTO feeds (id, group_id, name, link, site_url) VALUES (3, 1, 'F', 'https://example.com/f.xml', '');
				INSERT INTO settings (id, locale) VALUES (1, 'de');`,
			want: sql.NullString{String: "off", Valid: true},
		},
		{
			name: "explicit choice is kept",
			seed: `INSERT INTO feeds (id, group_id, name, link, site_url) VALUES (3, 1, 'F', 'https://example.com/f.xml', '');
				INSERT INTO settings (id, auto_mark_read) VALUES (1, '10');`,
			want: sql.NullString{String: "10", Valid: true},
		},
		{
			name: "database without feeds is a new install and stays null",
			seed: ``,
			want: sql.NullString{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "pre013.db")
			pre, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatalf("open pre-013 db: %v", err)
			}
			applyMigrationsBefore(t, pre, 12)
			if tc.seed != "" {
				if _, err := pre.Exec(tc.seed); err != nil {
					t.Fatalf("seed: %v", err)
				}
			}
			if err := pre.Close(); err != nil {
				t.Fatalf("close pre-013 db: %v", err)
			}

			store, err := New(dbPath)
			if err != nil {
				t.Fatalf("New() migrating pre-013 db: %v", err)
			}
			defer closeStore(t, store)

			var got sql.NullString
			err = store.db.QueryRow(`SELECT auto_mark_read FROM settings WHERE id = 1`).Scan(&got)
			if err != nil && err != sql.ErrNoRows {
				t.Fatalf("query auto_mark_read: %v", err)
			}
			if got != tc.want {
				t.Fatalf("auto_mark_read = %+v, want %+v", got, tc.want)
			}
		})
	}
}
