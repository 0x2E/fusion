package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/0x2E/fusion/internal/model"
)

func closeStore(t *testing.T, store *Store) {
	t.Helper()
	if err := store.Close(); err != nil {
		t.Errorf("failed to close database: %v", err)
	}
}

// templateDBDir holds the migrated template database; TestMain removes it.
var templateDBDir string

// migratedTemplateDB returns the path of a fully migrated, closed database.
// Applying every migration costs ~160ms per New under -race and dominated this
// package's runtime, so tests start from a copy of this file instead.
var migratedTemplateDB = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "fusion-store-test-")
	if err != nil {
		return "", err
	}
	templateDBDir = dir

	path := filepath.Join(dir, "template.db")
	s, err := New(path)
	if err != nil {
		return "", err
	}
	// Closing the last connection checkpoints the WAL, leaving one
	// self-contained file to copy.
	if err := s.Close(); err != nil {
		return "", err
	}
	return path, nil
})

func TestMain(m *testing.M) {
	code := m.Run()
	if templateDBDir != "" {
		_ = os.RemoveAll(templateDBDir)
	}
	os.Exit(code)
}

// setupTestDB opens a store on a private copy of the migrated template. Tests
// that exercise migrating an empty database must use setupFreshTestDB.
func setupTestDB(t *testing.T) (*Store, string) {
	t.Helper()

	template, err := migratedTemplateDB()
	if err != nil {
		t.Fatalf("create migrated template database: %v", err)
	}
	data, err := os.ReadFile(template)
	if err != nil {
		t.Fatalf("read template database: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "test.db")
	if err := os.WriteFile(dbPath, data, 0o600); err != nil {
		t.Fatalf("copy template database: %v", err)
	}

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("failed to create test database: %v", err)
	}

	return store, dbPath
}

// setupFreshTestDB opens a store on an empty database, so New runs every
// migration. Use it only where the migration itself is under test.
func setupFreshTestDB(t *testing.T) (*Store, string) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("failed to create test database: %v", err)
	}

	return store, dbPath
}

func mustCreateGroup(t *testing.T, store *Store, name string) *model.Group {
	t.Helper()

	group, err := store.CreateGroup(name)
	if err != nil {
		t.Fatalf("CreateGroup() failed: %v", err)
	}

	return group
}

func mustCreateFeed(t *testing.T, store *Store, groupID int64, name, link, siteURL, proxy string) *model.Feed {
	t.Helper()

	feed, err := store.CreateFeed(groupID, name, link, siteURL, proxy, nil, false)
	if err != nil {
		t.Fatalf("CreateFeed() failed: %v", err)
	}

	return feed
}

func mustCreateItem(t *testing.T, store *Store, feedID int64, guid, title, link, content string, pubDate int64) *model.Item {
	t.Helper()

	created, err := store.BatchCreateItemsIgnore(feedID, []BatchCreateItemInput{{
		GUID:    guid,
		Title:   title,
		Link:    link,
		Content: content,
		PubDate: pubDate,
	}})
	if err != nil {
		t.Fatalf("BatchCreateItemsIgnore() failed: %v", err)
	}
	if created != 1 {
		t.Fatalf("BatchCreateItemsIgnore() created %d items for %q, want 1", created, guid)
	}

	var id int64
	if err := store.db.QueryRow(`
		SELECT id FROM items WHERE feed_id = :feed_id AND guid = :guid
	`, sql.Named("feed_id", feedID), sql.Named("guid", guid)).Scan(&id); err != nil {
		t.Fatalf("find created item: %v", err)
	}
	item, err := store.GetItem(id)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}

	return item
}

func mustCreateBookmark(t *testing.T, store *Store, itemID *int64, feedID *int64, link, title, content string, pubDate int64, feedName string) *model.Bookmark {
	t.Helper()

	bookmark, err := store.CreateBookmark(itemID, feedID, link, title, content, pubDate, feedName)
	if err != nil {
		t.Fatalf("CreateBookmark() failed: %v", err)
	}

	return bookmark
}

func TestNew(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")

	store, err := New(dbPath)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer closeStore(t, store)

	// Verify database connection is alive
	if err := store.db.Ping(); err != nil {
		t.Errorf("database ping failed: %v", err)
	}
}

func TestClose(t *testing.T) {
	store, _ := setupTestDB(t)

	if err := store.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	// Verify connection is closed by attempting to ping
	if err := store.db.Ping(); err == nil {
		t.Error("expected ping to fail after Close(), but it succeeded")
	}
}

func TestNewInvalidPath(t *testing.T) {
	// Use an invalid path that should fail
	invalidPath := "/nonexistent/directory/test.db"

	_, err := New(invalidPath)
	if err == nil {
		t.Error("expected New() to fail with invalid path, but it succeeded")
	}
}

// foreign_keys and busy_timeout are per-connection settings, so a pragma set
// only on the first connection would silently vanish for every other pooled
// connection. Holding several connections open at once forces the pool to
// create new ones.
func TestNewAppliesPragmasToEveryConnection(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	ctx := context.Background()
	const connections = 3
	conns := make([]*sql.Conn, 0, connections)
	for range connections {
		conn, err := store.db.Conn(ctx)
		if err != nil {
			t.Fatalf("open connection: %v", err)
		}
		defer conn.Close()
		conns = append(conns, conn)
	}

	for i, conn := range conns {
		var foreignKeys, busyTimeout int
		var journalMode string
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			t.Fatalf("connection %d: read foreign_keys: %v", i, err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
			t.Fatalf("connection %d: read journal_mode: %v", i, err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			t.Fatalf("connection %d: read busy_timeout: %v", i, err)
		}

		if foreignKeys != 1 {
			t.Errorf("connection %d: foreign_keys = %d, want 1", i, foreignKeys)
		}
		if journalMode != "wal" {
			t.Errorf("connection %d: journal_mode = %q, want wal", i, journalMode)
		}
		if busyTimeout != 5000 {
			t.Errorf("connection %d: busy_timeout = %d, want 5000", i, busyTimeout)
		}
	}
}

// Foreign keys are only worth asserting if they actually bite: deleting a group
// that still has feeds must be refused by the schema, not just by handler code.
func TestForeignKeysAreEnforced(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Has feeds")
	mustCreateFeed(t, store, group.ID, "Feed", "https://example.com/feed.xml", "", "")

	if _, err := store.db.Exec(`DELETE FROM groups WHERE id = :id`, sql.Named("id", group.ID)); err == nil {
		t.Fatal("expected deleting a group with feeds to violate a foreign key")
	}
	if _, err := store.db.Exec(
		`INSERT INTO feeds (group_id, name, link) VALUES (:group_id, 'Orphan', 'https://orphan.example/feed.xml')`,
		sql.Named("group_id", 99999),
	); err == nil {
		t.Fatal("expected a feed in a nonexistent group to violate a foreign key")
	}
}
