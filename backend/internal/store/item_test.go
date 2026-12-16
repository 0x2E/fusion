package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/0x2E/fusion/internal/model"
)

func TestListItems(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed1 := mustCreateFeed(t, store, group.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "")
	feed2 := mustCreateFeed(t, store, group.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "")

	// Create items with deterministic pub_date ordering.
	item1 := mustCreateItem(t, store, feed1.ID, "guid-1", "Item 1", "https://example.com/1", "Content 1", 100)
	item2 := mustCreateItem(t, store, feed1.ID, "guid-2", "Item 2", "https://example.com/2", "Content 2", 200)
	item3 := mustCreateItem(t, store, feed2.ID, "guid-3", "Item 3", "https://example.com/3", "Content 3", 300)

	// Mark item2 as read
	if err := store.UpdateItemUnread(item2.ID, false); err != nil {
		t.Fatalf("UpdateItemUnread() failed: %v", err)
	}

	t.Run("list all items", func(t *testing.T) {
		items, err := store.ListItems(ListItemsParams{})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 3 {
			t.Errorf("expected 3 items, got %d", len(items))
		}
	})

	t.Run("filter by feed_id", func(t *testing.T) {
		items, err := store.ListItems(ListItemsParams{FeedID: &feed1.ID})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 2 {
			t.Errorf("expected 2 items for feed1, got %d", len(items))
		}
	})

	t.Run("filter by unread=true", func(t *testing.T) {
		unread := true
		items, err := store.ListItems(ListItemsParams{Unread: &unread})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 2 {
			t.Errorf("expected 2 unread items, got %d", len(items))
		}
	})

	t.Run("filter by unread=false", func(t *testing.T) {
		unread := false
		items, err := store.ListItems(ListItemsParams{Unread: &unread})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 1 {
			t.Errorf("expected 1 read item, got %d", len(items))
		}
	})

	t.Run("pagination with limit and cursor", func(t *testing.T) {
		// First page: no cursor, returns the 2 newest items (item3 @300, item2 @200).
		page1, err := store.ListItems(ListItemsParams{Limit: 2})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(page1) != 2 {
			t.Fatalf("expected 2 items on first page, got %d", len(page1))
		}
		if page1[0].ID != item3.ID || page1[1].ID != item2.ID {
			t.Errorf("expected first page [item3, item2], got ids [%d, %d]", page1[0].ID, page1[1].ID)
		}

		// Second page: cursor from the last item of page1 (item2).
		last := page1[len(page1)-1]
		page2, err := store.ListItems(ListItemsParams{
			Limit:         2,
			BeforePubDate: &last.PubDate,
			BeforeID:      &last.ID,
		})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(page2) != 1 {
			t.Fatalf("expected 1 item on second page, got %d", len(page2))
		}
		if page2[0].ID != item1.ID {
			t.Errorf("expected second page [item1], got id %d", page2[0].ID)
		}

		// Beyond-last page: cursor from the final item returns nothing.
		last = page2[len(page2)-1]
		page3, err := store.ListItems(ListItemsParams{
			Limit:         2,
			BeforePubDate: &last.PubDate,
			BeforeID:      &last.ID,
		})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(page3) != 0 {
			t.Errorf("expected empty page beyond last item, got %d", len(page3))
		}
	})

	t.Run("order by pub_date", func(t *testing.T) {
		items, err := store.ListItems(ListItemsParams{OrderBy: "pub_date"})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 3 {
			t.Fatalf("expected 3 items, got %d", len(items))
		}
		if items[0].ID != item3.ID || items[1].ID != item2.ID || items[2].ID != item1.ID {
			t.Error("items not ordered by pub_date DESC")
		}
	})

	t.Run("stable order when pub_date ties", func(t *testing.T) {
		if _, err := store.db.Exec(
			`UPDATE items SET pub_date = :pub_date`,
			sql.Named("pub_date", int64(100)),
		); err != nil {
			t.Fatalf("failed to set pub_date for tie test: %v", err)
		}

		items, err := store.ListItems(ListItemsParams{OrderBy: "pub_date"})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 3 {
			t.Fatalf("expected 3 items, got %d", len(items))
		}
		if items[0].ID != item3.ID || items[1].ID != item2.ID || items[2].ID != item1.ID {
			t.Error("items not ordered by pub_date DESC, id DESC")
		}
	})

	t.Run("order by created_at", func(t *testing.T) {
		if _, err := store.db.Exec(
			`UPDATE items SET created_at = :created_at WHERE id = :id`,
			sql.Named("created_at", int64(100)),
			sql.Named("id", item1.ID),
		); err != nil {
			t.Fatalf("failed to set created_at: %v", err)
		}
		if _, err := store.db.Exec(
			`UPDATE items SET created_at = :created_at WHERE id = :id`,
			sql.Named("created_at", int64(200)),
			sql.Named("id", item2.ID),
		); err != nil {
			t.Fatalf("failed to set created_at: %v", err)
		}
		if _, err := store.db.Exec(
			`UPDATE items SET created_at = :created_at WHERE id = :id`,
			sql.Named("created_at", int64(300)),
			sql.Named("id", item3.ID),
		); err != nil {
			t.Fatalf("failed to set created_at: %v", err)
		}

		items, err := store.ListItems(ListItemsParams{OrderBy: "created_at"})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 3 {
			t.Fatalf("expected 3 items, got %d", len(items))
		}
		if items[0].ID != item3.ID || items[1].ID != item2.ID || items[2].ID != item1.ID {
			t.Error("items not ordered by created_at DESC")
		}
	})

	t.Run("stable order when created_at ties", func(t *testing.T) {
		if _, err := store.db.Exec(`UPDATE items SET created_at = :created_at`, sql.Named("created_at", int64(100))); err != nil {
			t.Fatalf("failed to set created_at for tie test: %v", err)
		}

		items, err := store.ListItems(ListItemsParams{OrderBy: "created_at"})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
		if len(items) != 3 {
			t.Fatalf("expected 3 items, got %d", len(items))
		}
		if items[0].ID != item3.ID || items[1].ID != item2.ID || items[2].ID != item1.ID {
			t.Error("items not ordered by created_at DESC, id DESC")
		}
	})
}

func TestListItemsFilterByGroupID(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group1 := mustCreateGroup(t, store, "Group 1")
	group2 := mustCreateGroup(t, store, "Group 2")

	feed1 := mustCreateFeed(t, store, group1.ID, "Feed 1", "https://example.com/group1", "https://example.com", "")
	feed2 := mustCreateFeed(t, store, group2.ID, "Feed 2", "https://example.com/group2", "https://example.com", "")

	mustCreateItem(t, store, feed1.ID, "guid-1", "Item 1", "https://example.com/1", "Content 1", 100)
	mustCreateItem(t, store, feed2.ID, "guid-2", "Item 2", "https://example.com/2", "Content 2", 200)

	items, err := store.ListItems(ListItemsParams{GroupID: &group1.ID})
	if err != nil {
		t.Fatalf("ListItems() failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item for group1, got %d", len(items))
	}
	if items[0].FeedID != feed1.ID {
		t.Errorf("expected item to be from feed1, got feed_id=%d", items[0].FeedID)
	}
}

func TestGetItem(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	created := mustCreateItem(t, store, feed.ID, "guid-1", "Test Item", "https://example.com/1", "Content", 123)

	item, err := store.GetItem(created.ID)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}

	if item.ID != created.ID || item.Title != created.Title {
		t.Error("retrieved item doesn't match created item")
	}

	_, err = store.GetItem(99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-existent item, got %v", err)
	}
}

func TestCreateItem(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	guid := "unique-guid-1"
	title := "Test Item"
	link := "https://example.com/item"
	content := "Test content"
	pubDate := int64(123)

	item := mustCreateItem(t, store, feed.ID, guid, title, link, content, pubDate)

	if item.GUID != guid || item.Title != title || item.Link != link || item.Content != content {
		t.Error("item fields don't match input")
	}

	if !item.Unread {
		t.Error("expected unread to default to true")
	}

	if item.ID == 0 || item.CreatedAt == 0 {
		t.Error("expected auto-populated fields to be set")
	}

	_, err := store.CreateItem(feed.ID, guid, "Different Title", link, content, pubDate)
	if err == nil {
		t.Error("expected error when creating duplicate feed_id+guid, got nil")
	}
}

func TestUpdateItemUnread(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")
	item := mustCreateItem(t, store, feed.ID, "guid-1", "Test Item", "https://example.com/1", "Content", 123)

	if err := store.UpdateItemUnread(item.ID, false); err != nil {
		t.Fatalf("UpdateItemUnread() failed: %v", err)
	}

	updated, err := store.GetItem(item.ID)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}
	if updated.Unread {
		t.Error("expected unread to be false")
	}

	if err := store.UpdateItemUnread(item.ID, true); err != nil {
		t.Fatalf("UpdateItemUnread() failed: %v", err)
	}

	updated2, err := store.GetItem(item.ID)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}
	if !updated2.Unread {
		t.Error("expected unread to be true")
	}
}

func TestUpdateItemUnreadNotFound(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	err := store.UpdateItemUnread(99999, false)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestBatchUpdateItemsUnread(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	item1 := mustCreateItem(t, store, feed.ID, "guid-1", "Item 1", "https://example.com/1", "Content 1", 100)
	item2 := mustCreateItem(t, store, feed.ID, "guid-2", "Item 2", "https://example.com/2", "Content 2", 200)
	item3 := mustCreateItem(t, store, feed.ID, "guid-3", "Item 3", "https://example.com/3", "Content 3", 300)

	ids := []int64{item1.ID, item2.ID}
	if err := store.BatchUpdateItemsUnread(ids, false); err != nil {
		t.Fatalf("BatchUpdateItemsUnread() failed: %v", err)
	}

	updated1, err := store.GetItem(item1.ID)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}
	updated2, err := store.GetItem(item2.ID)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}
	updated3, err := store.GetItem(item3.ID)
	if err != nil {
		t.Fatalf("GetItem() failed: %v", err)
	}

	if updated1.Unread || updated2.Unread {
		t.Error("expected items 1 and 2 to be read")
	}
	if !updated3.Unread {
		t.Error("expected item 3 to remain unread")
	}

	if err := store.BatchUpdateItemsUnread([]int64{}, true); err != nil {
		t.Errorf("BatchUpdateItemsUnread() with empty ids should not error: %v", err)
	}
}

func TestBatchUpdateItemsUnreadChunked(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Chunk Group")
	feed := mustCreateFeed(t, store, group.ID, "Chunk Feed", "https://example.com/chunk-feed", "https://example.com", "")

	inputs := make([]BatchCreateItemInput, 0, 520)
	for i := range 520 {
		inputs = append(inputs, BatchCreateItemInput{
			GUID:    fmt.Sprintf("chunk-guid-%d", i),
			Title:   "Chunk Item",
			Link:    fmt.Sprintf("https://example.com/chunk/%d", i),
			Content: "Chunk Content",
			PubDate: int64(1000 + i),
		})
	}

	created, err := store.BatchCreateItemsIgnore(feed.ID, inputs)
	if err != nil {
		t.Fatalf("BatchCreateItemsIgnore() failed: %v", err)
	}
	if created != len(inputs) {
		t.Fatalf("expected %d created items, got %d", len(inputs), created)
	}

	items, err := store.ListItems(ListItemsParams{FeedID: &feed.ID})
	if err != nil {
		t.Fatalf("ListItems() failed: %v", err)
	}

	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	if err := store.BatchUpdateItemsUnread(ids, false); err != nil {
		t.Fatalf("BatchUpdateItemsUnread() failed: %v", err)
	}

	unread := true
	unreadCount, err := store.CountItems(ListItemsParams{FeedID: &feed.ID, Unread: &unread})
	if err != nil {
		t.Fatalf("CountItems() failed: %v", err)
	}
	if unreadCount != 0 {
		t.Fatalf("expected 0 unread items, got %d", unreadCount)
	}
}

func TestReadScopeSummaryAndMarkRead(t *testing.T) {
	setup := func(t *testing.T) (*Store, *model.Group, *model.Group, *model.Feed, *model.Feed, *model.Item, *model.Item, *model.Item) {
		t.Helper()
		store, _ := setupTestDB(t)
		t.Cleanup(func() { closeStore(t, store) })

		group1 := mustCreateGroup(t, store, "Group 1")
		group2 := mustCreateGroup(t, store, "Group 2")
		feed1 := mustCreateFeed(t, store, group1.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "")
		feed2 := mustCreateFeed(t, store, group2.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "")

		item1 := mustCreateItem(t, store, feed1.ID, "guid-1", "Item 1", "https://example.com/1", "Content 1", 100)
		item2 := mustCreateItem(t, store, feed1.ID, "guid-2", "Item 2", "https://example.com/2", "Content 2", 200)
		item3 := mustCreateItem(t, store, feed2.ID, "guid-3", "Item 3", "https://example.com/3", "Content 3", 300)

		return store, group1, group2, feed1, feed2, item1, item2, item3
	}

	isUnread := func(t *testing.T, store *Store, itemID int64) bool {
		t.Helper()
		item, err := store.GetItem(itemID)
		if err != nil {
			t.Fatalf("GetItem(%d) failed: %v", itemID, err)
		}
		return item.Unread
	}

	t.Run("summarizes and marks one feed in scope", func(t *testing.T) {
		store, _, _, feed1, _, item1, item2, item3 := setup(t)

		summary, err := store.GetUnreadScopeSummary(ReadScopeParams{FeedID: &feed1.ID})
		if err != nil {
			t.Fatalf("GetUnreadScopeSummary() failed: %v", err)
		}
		if summary.Count != 2 || summary.Cutoff != item2.ID {
			t.Fatalf("expected count=2 cutoff=%d, got %+v", item2.ID, summary)
		}

		if err := store.MarkReadScopeUpTo(ReadScopeParams{FeedID: &feed1.ID}, summary.Cutoff); err != nil {
			t.Fatalf("MarkReadScopeUpTo() failed: %v", err)
		}
		if isUnread(t, store, item1.ID) || isUnread(t, store, item2.ID) {
			t.Error("expected feed1 items to be read")
		}
		if !isUnread(t, store, item3.ID) {
			t.Error("expected feed2 item to remain unread")
		}
	})

	t.Run("summarizes and marks one group in scope", func(t *testing.T) {
		store, group1, _, _, _, item1, item2, item3 := setup(t)

		summary, err := store.GetUnreadScopeSummary(ReadScopeParams{GroupID: &group1.ID})
		if err != nil {
			t.Fatalf("GetUnreadScopeSummary() failed: %v", err)
		}
		if summary.Count != 2 || summary.Cutoff != item2.ID {
			t.Fatalf("expected count=2 cutoff=%d, got %+v", item2.ID, summary)
		}

		if err := store.MarkReadScopeUpTo(ReadScopeParams{GroupID: &group1.ID}, summary.Cutoff); err != nil {
			t.Fatalf("MarkReadScopeUpTo() failed: %v", err)
		}
		if isUnread(t, store, item1.ID) || isUnread(t, store, item2.ID) {
			t.Error("expected group1 items to be read")
		}
		if !isUnread(t, store, item3.ID) {
			t.Error("expected other group item to remain unread")
		}
	})

	t.Run("summarizes and marks across all feeds", func(t *testing.T) {
		store, _, _, _, _, item1, item2, item3 := setup(t)

		summary, err := store.GetUnreadScopeSummary(ReadScopeParams{})
		if err != nil {
			t.Fatalf("GetUnreadScopeSummary() failed: %v", err)
		}
		if summary.Count != 3 || summary.Cutoff != item3.ID {
			t.Fatalf("expected count=3 cutoff=%d, got %+v", item3.ID, summary)
		}

		if err := store.MarkReadScopeUpTo(ReadScopeParams{}, summary.Cutoff); err != nil {
			t.Fatalf("MarkReadScopeUpTo() failed: %v", err)
		}
		for _, item := range []*model.Item{item1, item2, item3} {
			if isUnread(t, store, item.ID) {
				t.Errorf("expected item %d to be read", item.ID)
			}
		}
	})

	t.Run("starred scope only touches bookmarked items", func(t *testing.T) {
		store, _, _, _, _, item1, item2, item3 := setup(t)
		item1ID := item1.ID
		feedID := item1.FeedID
		mustCreateBookmark(t, store, &item1ID, &feedID, item1.Link, item1.Title, item1.Content, item1.PubDate, "Feed 1")
		// Orphaned bookmarks have no item and therefore no read state.
		mustCreateBookmark(t, store, nil, nil, "https://example.com/orphan", "Orphan", "Orphan", 400, "Old Feed")

		summary, err := store.GetUnreadScopeSummary(ReadScopeParams{Starred: true})
		if err != nil {
			t.Fatalf("GetUnreadScopeSummary() failed: %v", err)
		}
		if summary.Count != 1 || summary.Cutoff != item1.ID {
			t.Fatalf("expected count=1 cutoff=%d, got %+v", item1.ID, summary)
		}

		if err := store.MarkReadScopeUpTo(ReadScopeParams{Starred: true}, summary.Cutoff); err != nil {
			t.Fatalf("MarkReadScopeUpTo() failed: %v", err)
		}
		if isUnread(t, store, item1.ID) {
			t.Error("expected starred item to be read")
		}
		if !isUnread(t, store, item2.ID) || !isUnread(t, store, item3.ID) {
			t.Error("expected unbookmarked items to remain unread")
		}
	})

	t.Run("cutoff excludes newer items", func(t *testing.T) {
		store, _, _, feed1, _, item1, item2, _ := setup(t)

		// Snapshot with only item1 unread, then make item2 unread again to
		// stand in for an item pulled after the count was shown.
		if err := store.UpdateItemUnread(item2.ID, false); err != nil {
			t.Fatalf("UpdateItemUnread() failed: %v", err)
		}
		summary, err := store.GetUnreadScopeSummary(ReadScopeParams{FeedID: &feed1.ID})
		if err != nil {
			t.Fatalf("GetUnreadScopeSummary() failed: %v", err)
		}
		if err := store.UpdateItemUnread(item2.ID, true); err != nil {
			t.Fatalf("UpdateItemUnread() failed: %v", err)
		}

		if summary.Count != 1 || summary.Cutoff != item1.ID {
			t.Fatalf("expected count=1 cutoff=%d, got %+v", item1.ID, summary)
		}
		if err := store.MarkReadScopeUpTo(ReadScopeParams{FeedID: &feed1.ID}, summary.Cutoff); err != nil {
			t.Fatalf("MarkReadScopeUpTo() failed: %v", err)
		}
		if isUnread(t, store, item1.ID) {
			t.Error("expected item within cutoff to be read")
		}
		if !isUnread(t, store, item2.ID) {
			t.Error("expected newer item past cutoff to remain unread")
		}
	})
}

func TestItemExists(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	guid := "test-guid"
	mustCreateItem(t, store, feed.ID, guid, "Test Item", "https://example.com/1", "Content", 123)

	exists, err := store.ItemExists(feed.ID, guid)
	if err != nil {
		t.Fatalf("ItemExists() failed: %v", err)
	}
	if !exists {
		t.Error("expected item to exist")
	}

	exists, err = store.ItemExists(feed.ID, "nonexistent-guid")
	if err != nil {
		t.Fatalf("ItemExists() failed: %v", err)
	}
	if exists {
		t.Error("expected item not to exist")
	}
}

func TestSearchItemsUsesFTS(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Search Group")
	feed := mustCreateFeed(t, store, group.ID, "Search Feed", "https://example.com/search.xml", "https://example.com", "")

	mustCreateItem(t, store, feed.ID, "s-1", "Go Concurrency", "https://example.com/a", "channels and goroutines", 100)
	item2 := mustCreateItem(t, store, feed.ID, "s-2", "Daily Notes", "https://example.com/b", "golang release", 200)

	results, err := store.SearchItems("gol", 10)
	if err != nil {
		t.Fatalf("SearchItems() failed: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected non-empty search results")
	}
	if results[0].ID != item2.ID {
		t.Fatalf("expected latest matching item first, got id=%d", results[0].ID)
	}
}

func TestSearchItemsFTSReflectsUpdateAndDelete(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "FTS Group")
	feed := mustCreateFeed(t, store, group.ID, "FTS Feed", "https://example.com/fts.xml", "https://example.com", "")

	item := mustCreateItem(t, store, feed.ID, "fts-1", "Title", "https://example.com/fts", "alpha token", 100)

	results, err := store.SearchItems("alpha", 10)
	if err != nil {
		t.Fatalf("SearchItems() failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result for alpha, got %d", len(results))
	}

	if _, err := store.db.Exec(`UPDATE items SET content = :content WHERE id = :id`, sql.Named("content", "beta token"), sql.Named("id", item.ID)); err != nil {
		t.Fatalf("update item content failed: %v", err)
	}

	results, err = store.SearchItems("alpha", 10)
	if err != nil {
		t.Fatalf("SearchItems() failed: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("expected 0 results for alpha after update, got %d", len(results))
	}

	results, err = store.SearchItems("beta", 10)
	if err != nil {
		t.Fatalf("SearchItems() failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result for beta after update, got %d", len(results))
	}

	if _, err := store.db.Exec(`DELETE FROM items WHERE id = :id`, sql.Named("id", item.ID)); err != nil {
		t.Fatalf("delete item failed: %v", err)
	}

	results, err = store.SearchItems("beta", 10)
	if err != nil {
		t.Fatalf("SearchItems() failed: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("expected 0 results for beta after delete, got %d", len(results))
	}
}

func TestListItemsAscending(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Group")
	feed := mustCreateFeed(t, store, group.ID, "Feed", "https://example.com/feed", "https://example.com", "")

	item1 := mustCreateItem(t, store, feed.ID, "guid-1", "Item 1", "https://example.com/1", "Content 1", 100)
	item2 := mustCreateItem(t, store, feed.ID, "guid-2", "Item 2", "https://example.com/2", "Content 2", 200)
	item3 := mustCreateItem(t, store, feed.ID, "guid-3", "Item 3", "https://example.com/3", "Content 3", 300)

	items, err := store.ListItems(ListItemsParams{SortAsc: true})
	if err != nil {
		t.Fatalf("ListItems() failed: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	if items[0].ID != item1.ID || items[1].ID != item2.ID || items[2].ID != item3.ID {
		t.Error("items not ordered oldest first")
	}
}

func TestListItemsAscendingCursorPagination(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Group")
	feed := mustCreateFeed(t, store, group.ID, "Feed", "https://example.com/feed", "https://example.com", "")

	item1 := mustCreateItem(t, store, feed.ID, "guid-1", "Item 1", "https://example.com/1", "Content 1", 100)
	item2 := mustCreateItem(t, store, feed.ID, "guid-2", "Item 2", "https://example.com/2", "Content 2", 200)
	item3 := mustCreateItem(t, store, feed.ID, "guid-3", "Item 3", "https://example.com/3", "Content 3", 200) // tie with item2
	item4 := mustCreateItem(t, store, feed.ID, "guid-4", "Item 4", "https://example.com/4", "Content 4", 300)

	seen := map[int64]int{}
	var pages [][]int64

	page, err := store.ListItems(ListItemsParams{Limit: 2, SortAsc: true})
	if err != nil {
		t.Fatalf("ListItems() failed: %v", err)
	}
	for len(page) > 0 {
		ids := make([]int64, len(page))
		for i, item := range page {
			ids[i] = item.ID
			seen[item.ID]++
		}
		pages = append(pages, ids)

		last := page[len(page)-1]
		page, err = store.ListItems(ListItemsParams{
			Limit:         2,
			SortAsc:       true,
			BeforePubDate: &last.PubDate,
			BeforeID:      &last.ID,
		})
		if err != nil {
			t.Fatalf("ListItems() failed: %v", err)
		}
	}

	wantPages := [][]int64{
		{item1.ID, item2.ID},
		{item3.ID, item4.ID},
	}
	if len(pages) != len(wantPages) {
		t.Fatalf("expected %d pages, got %d: %v", len(wantPages), len(pages), pages)
	}
	for i := range wantPages {
		if len(pages[i]) != len(wantPages[i]) {
			t.Fatalf("page %d: expected %v, got %v", i+1, wantPages[i], pages[i])
		}
		for j := range wantPages[i] {
			if pages[i][j] != wantPages[i][j] {
				t.Errorf("page %d: expected %v, got %v", i+1, wantPages[i], pages[i])
			}
		}
	}
	for _, item := range []int64{item1.ID, item2.ID, item3.ID, item4.ID} {
		if seen[item] != 1 {
			t.Errorf("item %d returned %d times, want exactly once", item, seen[item])
		}
	}
}

func TestSearchItemsFallsBackOnFTSSyntaxError(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Syntax Error Group")
	feed := mustCreateFeed(t, store, group.ID, "Syntax Error Feed", "https://example.com/syntax.xml", "https://example.com", "")
	mustCreateItem(t, store, feed.ID, "syntax-1", "Alpha", "https://example.com/syntax/1", "beta", 100)

	// A NUL byte makes the generated FTS5 MATCH expression malformed; the
	// user-facing search must still succeed through the LIKE fallback.
	results, err := store.SearchItems("alpha\x00", 10)
	if err != nil {
		t.Fatalf("SearchItems() with malformed FTS input failed: %v", err)
	}
	if len(results) != 1 || results[0].Title != "Alpha" {
		t.Fatalf("expected the LIKE fallback to find Alpha, got %+v", results)
	}
}

func TestSearchItemsReturnsNonSyntaxDatabaseErrors(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Broken Index Group")
	feed := mustCreateFeed(t, store, group.ID, "Broken Index Feed", "https://example.com/broken.xml", "https://example.com", "")
	mustCreateItem(t, store, feed.ID, "broken-1", "Alpha", "https://example.com/broken/1", "beta", 100)

	if _, err := store.db.Exec(`DROP TABLE items_fts`); err != nil {
		t.Fatalf("drop FTS index: %v", err)
	}

	if _, err := store.SearchItems("alpha", 10); err == nil {
		t.Fatal("expected a non-syntax FTS error to be returned instead of falling back to LIKE")
	}
}
