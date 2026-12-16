package store

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/0x2E/fusion/internal/model"
)

func TestListBookmarks(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	// Test empty list
	bookmarks, err := store.ListBookmarks(ListBookmarksParams{Limit: 10})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	if len(bookmarks) != 0 {
		t.Errorf("expected 0 bookmarks, got %d", len(bookmarks))
	}

	pubDate := int64(123)
	b1 := mustCreateBookmark(t, store, nil, nil, "https://example.com/1", "Bookmark 1", "Content 1", pubDate, "Feed 1")
	b2 := mustCreateBookmark(t, store, nil, nil, "https://example.com/2", "Bookmark 2", "Content 2", pubDate, "Feed 2")
	b3 := mustCreateBookmark(t, store, nil, nil, "https://example.com/3", "Bookmark 3", "Content 3", pubDate, "Feed 3")

	// Make created_at deterministic (avoid time.Sleep + unixepoch() 1s resolution)
	if _, err := store.db.Exec(
		`UPDATE bookmarks SET created_at = :created_at WHERE id = :id`,
		sql.Named("created_at", int64(100)),
		sql.Named("id", b1.ID),
	); err != nil {
		t.Fatalf("failed to set created_at: %v", err)
	}
	if _, err := store.db.Exec(
		`UPDATE bookmarks SET created_at = :created_at WHERE id = :id`,
		sql.Named("created_at", int64(200)),
		sql.Named("id", b2.ID),
	); err != nil {
		t.Fatalf("failed to set created_at: %v", err)
	}
	if _, err := store.db.Exec(
		`UPDATE bookmarks SET created_at = :created_at WHERE id = :id`,
		sql.Named("created_at", int64(300)),
		sql.Named("id", b3.ID),
	); err != nil {
		t.Fatalf("failed to set created_at: %v", err)
	}

	t.Run("list all bookmarks ordered by created_at DESC", func(t *testing.T) {
		bookmarks, err := store.ListBookmarks(ListBookmarksParams{Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}

		if len(bookmarks) != 3 {
			t.Fatalf("expected 3 bookmarks, got %d", len(bookmarks))
		}

		// Should be in descending order (newest first)
		if bookmarks[0].ID != b3.ID || bookmarks[1].ID != b2.ID || bookmarks[2].ID != b1.ID {
			t.Error("bookmarks not ordered by created_at DESC")
		}
	})

	t.Run("pagination with limit", func(t *testing.T) {
		bookmarks, err := store.ListBookmarks(ListBookmarksParams{Limit: 2})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}

		if len(bookmarks) != 2 {
			t.Errorf("expected 2 bookmarks with limit=2, got %d", len(bookmarks))
		}
	})

	t.Run("pagination with cursor", func(t *testing.T) {
		// First page: no cursor, returns the 2 newest (b3 @300, b2 @200).
		page1, err := store.ListBookmarks(ListBookmarksParams{Limit: 2})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if len(page1) != 2 {
			t.Fatalf("expected 2 bookmarks on first page, got %d", len(page1))
		}
		if page1[0].ID != b3.ID || page1[1].ID != b2.ID {
			t.Errorf("expected first page [b3, b2], got ids [%d, %d]", page1[0].ID, page1[1].ID)
		}

		// Second page: cursor from the last item of page1 (b2).
		last := page1[len(page1)-1]
		page2, err := store.ListBookmarks(ListBookmarksParams{
			Limit:           2,
			BeforeCreatedAt: &last.CreatedAt,
			BeforeID:        &last.ID,
		})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if len(page2) != 1 {
			t.Fatalf("expected 1 bookmark on second page, got %d", len(page2))
		}
		if page2[0].ID != b1.ID {
			t.Errorf("expected second page [b1], got id %d", page2[0].ID)
		}

		// Beyond-last page: cursor from the final item returns nothing.
		last = page2[len(page2)-1]
		page3, err := store.ListBookmarks(ListBookmarksParams{
			Limit:           2,
			BeforeCreatedAt: &last.CreatedAt,
			BeforeID:        &last.ID,
		})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if len(page3) != 0 {
			t.Errorf("expected empty page beyond last item, got %d", len(page3))
		}
	})

	t.Run("stable order when created_at ties", func(t *testing.T) {
		if _, err := store.db.Exec(`UPDATE bookmarks SET created_at = :created_at`, sql.Named("created_at", int64(100))); err != nil {
			t.Fatalf("failed to set created_at for tie test: %v", err)
		}

		bookmarks, err := store.ListBookmarks(ListBookmarksParams{Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if len(bookmarks) != 3 {
			t.Fatalf("expected 3 bookmarks, got %d", len(bookmarks))
		}
		if bookmarks[0].ID != b3.ID || bookmarks[1].ID != b2.ID || bookmarks[2].ID != b1.ID {
			t.Error("bookmarks not ordered by created_at DESC, id DESC")
		}
	})
}

func TestListBookmarksFilters(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group1 := mustCreateGroup(t, store, "Group 1")
	group2 := mustCreateGroup(t, store, "Group 2")
	feedA := mustCreateFeed(t, store, group1.ID, "Feed A", "https://example.com/a", "https://example.com", "")
	feedB := mustCreateFeed(t, store, group1.ID, "Feed B", "https://example.com/b", "https://example.com", "")
	feedC := mustCreateFeed(t, store, group2.ID, "Feed C", "https://example.com/c", "https://example.com", "")

	// Linked items carry real unread state; orphan bookmark has feed_id=0.
	itemA := mustCreateItem(t, store, feedA.ID, "guid-a", "Item A", "https://example.com/ia", "Content", 100) // unread (default)
	itemB := mustCreateItem(t, store, feedB.ID, "guid-b", "Item B", "https://example.com/ib", "Content", 100)
	if err := store.BatchUpdateItemsUnread([]int64{itemB.ID}, false); err != nil {
		t.Fatalf("mark itemB read: %v", err)
	}

	mustCreateBookmark(t, store, &itemA.ID, &itemA.FeedID, itemA.Link, itemA.Title, itemA.Content, itemA.PubDate, feedA.Name)
	mustCreateBookmark(t, store, &itemB.ID, &itemB.FeedID, itemB.Link, itemB.Title, itemB.Content, itemB.PubDate, feedB.Name)
	// Bookmark linked to feedC but without an item (orphan with known feed).
	mustCreateBookmark(t, store, nil, &feedC.ID, "https://example.com/ic", "Orphan C", "Content", 100, feedC.Name)
	// Bookmark whose source feed is gone entirely (feed_id = NULL).
	mustCreateBookmark(t, store, nil, nil, "https://example.com/orphan", "Orphan", "Content", 100, "Gone Feed")

	t.Run("filter by feed_id", func(t *testing.T) {
		got, err := store.ListBookmarks(ListBookmarksParams{FeedID: &feedA.ID, Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if len(got) != 1 || got[0].FeedID == nil || *got[0].FeedID != feedA.ID {
			t.Errorf("expected only feedA bookmark, got %d", len(got))
		}

		count, err := store.CountBookmarks(ListBookmarksParams{FeedID: &feedA.ID})
		if err != nil {
			t.Fatalf("CountBookmarks() failed: %v", err)
		}
		if count != 1 {
			t.Errorf("expected count 1 for feedA, got %d", count)
		}
	})

	t.Run("filter by group_id joins feeds", func(t *testing.T) {
		got, err := store.ListBookmarks(ListBookmarksParams{GroupID: &group1.ID, Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		// feedA + feedB belong to group1; feedC and orphan excluded.
		if len(got) != 2 {
			t.Errorf("expected 2 bookmarks in group1, got %d", len(got))
		}

		count, err := store.CountBookmarks(ListBookmarksParams{GroupID: &group1.ID})
		if err != nil {
			t.Fatalf("CountBookmarks() failed: %v", err)
		}
		if count != 2 {
			t.Errorf("expected count 2 for group1, got %d", count)
		}
	})

	t.Run("unread mirrors linked item", func(t *testing.T) {
		got, err := store.ListBookmarks(ListBookmarksParams{FeedID: &feedA.ID, Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if !got[0].Unread {
			t.Error("expected bookmark of unread itemA to be unread")
		}

		gotB, err := store.ListBookmarks(ListBookmarksParams{FeedID: &feedB.ID, Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		if gotB[0].Unread {
			t.Error("expected bookmark of read itemB to be read")
		}
	})

	t.Run("orphan bookmark has nil feed_id and reads as read", func(t *testing.T) {
		got, err := store.ListBookmarks(ListBookmarksParams{Limit: 10})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
		var orphan *model.Bookmark
		for _, b := range got {
			if b.FeedID == nil {
				orphan = b
			}
		}
		if orphan == nil {
			t.Fatal("expected an orphan bookmark with nil feed_id")
		}
		if orphan.Unread {
			t.Error("expected orphan bookmark to read as read")
		}
	})

	t.Run("pagination applies after feed_id filter", func(t *testing.T) {
		// Fresh feed keeps the count deterministic and isolated from earlier subtests.
		pagFeed := mustCreateFeed(t, store, group1.ID, "Pag Feed", "https://example.com/pag", "https://example.com", "")
		const n = 4
		ids := make([]int64, n)
		for i := 0; i < n; i++ {
			b := mustCreateBookmark(t, store, nil, &pagFeed.ID, fmt.Sprintf("https://example.com/pag/%d", i+1), "Pag", "Content", 100, pagFeed.Name)
			ids[i] = b.ID
			// Deterministic created_at (DESC order: highest value sorts first).
			if _, err := store.db.Exec(
				`UPDATE bookmarks SET created_at = :created_at WHERE id = :id`,
				sql.Named("created_at", int64(100*(i+1))),
				sql.Named("id", b.ID),
			); err != nil {
				t.Fatalf("failed to set created_at: %v", err)
			}
		}

		total, err := store.CountBookmarks(ListBookmarksParams{FeedID: &pagFeed.ID})
		if err != nil {
			t.Fatalf("CountBookmarks() failed: %v", err)
		}
		if total != n {
			t.Fatalf("expected filtered count %d, got %d", n, total)
		}

		// Page 1: newest two -> ids[3], ids[2].
		page1, err := store.ListBookmarks(ListBookmarksParams{FeedID: &pagFeed.ID, Limit: 2})
		if err != nil {
			t.Fatalf("ListBookmarks() page1 failed: %v", err)
		}
		if len(page1) != 2 {
			t.Fatalf("expected page1 len 2, got %d", len(page1))
		}
		if page1[0].ID != ids[3] || page1[1].ID != ids[2] {
			t.Errorf("page1 order = [%d, %d], want [%d, %d]", page1[0].ID, page1[1].ID, ids[3], ids[2])
		}

		// Page 2: cursor past page1's last item -> ids[1], ids[0].
		last := page1[len(page1)-1]
		page2, err := store.ListBookmarks(ListBookmarksParams{
			FeedID:          &pagFeed.ID,
			Limit:           2,
			BeforeCreatedAt: &last.CreatedAt,
			BeforeID:        &last.ID,
		})
		if err != nil {
			t.Fatalf("ListBookmarks() page2 failed: %v", err)
		}
		if len(page2) != 2 {
			t.Fatalf("expected page2 len 2, got %d", len(page2))
		}
		if page2[0].ID != ids[1] || page2[1].ID != ids[0] {
			t.Errorf("page2 order = [%d, %d], want [%d, %d]", page2[0].ID, page2[1].ID, ids[1], ids[0])
		}

		// Past the last page returns nothing while count stays full.
		last = page2[len(page2)-1]
		page3, err := store.ListBookmarks(ListBookmarksParams{
			FeedID:          &pagFeed.ID,
			Limit:           2,
			BeforeCreatedAt: &last.CreatedAt,
			BeforeID:        &last.ID,
		})
		if err != nil {
			t.Fatalf("ListBookmarks() page3 failed: %v", err)
		}
		if len(page3) != 0 {
			t.Errorf("expected empty page3, got %d", len(page3))
		}
	})
}

func TestGetBookmark(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	created := mustCreateBookmark(t, store, nil, nil, "https://example.com/test", "Test Bookmark", "Content", 123, "Test Feed")

	// Get existing bookmark
	bookmark, err := store.GetBookmark(created.ID)
	if err != nil {
		t.Fatalf("GetBookmark() failed: %v", err)
	}

	if bookmark.ID != created.ID || bookmark.Title != created.Title {
		t.Error("retrieved bookmark doesn't match created bookmark")
	}

	// Get non-existent bookmark
	_, err = store.GetBookmark(99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-existent bookmark, got %v", err)
	}
}

func TestCreateBookmark(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	t.Run("create bookmark with item_id", func(t *testing.T) {
		group := mustCreateGroup(t, store, "Test Group")
		feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")
		item := mustCreateItem(t, store, feed.ID, "guid-1", "Test Item", "https://example.com/item", "Content", 123)

		bookmark := mustCreateBookmark(t, store, &item.ID, &item.FeedID, item.Link, item.Title, item.Content, item.PubDate, "Test Feed")

		if bookmark.ItemID == nil || *bookmark.ItemID != item.ID {
			t.Error("expected item_id to be set")
		}

		if bookmark.Link != item.Link || bookmark.Title != item.Title {
			t.Error("bookmark fields don't match input")
		}

		if bookmark.ID == 0 || bookmark.CreatedAt == 0 {
			t.Error("expected auto-populated fields to be set")
		}
	})

	t.Run("create bookmark with NULL item_id", func(t *testing.T) {
		bookmark := mustCreateBookmark(t, store, nil, nil, "https://example.com/orphan", "Orphan Bookmark", "Content", 123, "Unknown Feed")

		if bookmark.ItemID != nil {
			t.Error("expected item_id to be NULL")
		}

		if bookmark.Link != "https://example.com/orphan" {
			t.Error("bookmark link doesn't match input")
		}
	})

	t.Run("unique constraint on link", func(t *testing.T) {
		link := "https://example.com/duplicate"
		mustCreateBookmark(t, store, nil, nil, link, "Bookmark 1", "Content", 123, "Feed")

		// Try to create duplicate
		_, err := store.CreateBookmark(nil, nil, link, "Bookmark 2", "Content", 123, "Feed")
		if !errors.Is(err, ErrConflict) {
			t.Errorf("expected ErrConflict when creating duplicate bookmark link, got %v", err)
		}
	})
}

func TestDeleteBookmark(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	bookmark := mustCreateBookmark(t, store, nil, nil, "https://example.com/test", "Test Bookmark", "Content", 123, "Test Feed")

	// Delete bookmark
	if err := store.DeleteBookmark(bookmark.ID); err != nil {
		t.Fatalf("DeleteBookmark() failed: %v", err)
	}

	// Verify deletion
	_, err := store.GetBookmark(bookmark.ID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after deletion, got %v", err)
	}
}

func TestFindBookmarkForItemByLink(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	link := "https://example.com/test"
	created := mustCreateBookmark(t, store, nil, nil, link, "Test Bookmark", "Content", 123, "Test Feed")

	got, err := store.FindBookmarkForItem(nil, link)
	if err != nil {
		t.Fatalf("FindBookmarkForItem() failed: %v", err)
	}
	if got.ID != created.ID {
		t.Fatalf("bookmark id = %d, want %d", got.ID, created.ID)
	}

	if _, err := store.FindBookmarkForItem(nil, "https://example.com/nonexistent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for a missing link, got %v", err)
	}
}

func TestListBookmarksAscendingCursorPagination(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	b1 := mustCreateBookmark(t, store, nil, nil, "https://example.com/1", "Bookmark 1", "Content 1", 100, "Feed")
	b2 := mustCreateBookmark(t, store, nil, nil, "https://example.com/2", "Bookmark 2", "Content 2", 100, "Feed")
	b3 := mustCreateBookmark(t, store, nil, nil, "https://example.com/3", "Bookmark 3", "Content 3", 100, "Feed")
	b4 := mustCreateBookmark(t, store, nil, nil, "https://example.com/4", "Bookmark 4", "Content 4", 100, "Feed")

	// Deterministic created_at with a tie between b2 and b3.
	for _, tc := range []struct {
		id        int64
		createdAt int64
	}{
		{b1.ID, 100},
		{b2.ID, 200},
		{b3.ID, 200},
		{b4.ID, 300},
	} {
		if _, err := store.db.Exec(
			`UPDATE bookmarks SET created_at = :created_at WHERE id = :id`,
			sql.Named("created_at", tc.createdAt),
			sql.Named("id", tc.id),
		); err != nil {
			t.Fatalf("failed to set created_at: %v", err)
		}
	}

	seen := map[int64]int{}
	var pages [][]int64

	page, err := store.ListBookmarks(ListBookmarksParams{Limit: 2, SortAsc: true})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	for len(page) > 0 {
		ids := make([]int64, len(page))
		for i, bookmark := range page {
			ids[i] = bookmark.ID
			seen[bookmark.ID]++
		}
		pages = append(pages, ids)

		last := page[len(page)-1]
		page, err = store.ListBookmarks(ListBookmarksParams{
			Limit:           2,
			SortAsc:         true,
			BeforeCreatedAt: &last.CreatedAt,
			BeforeID:        &last.ID,
		})
		if err != nil {
			t.Fatalf("ListBookmarks() failed: %v", err)
		}
	}

	wantPages := [][]int64{
		{b1.ID, b2.ID},
		{b3.ID, b4.ID},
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
	for _, bookmark := range []int64{b1.ID, b2.ID, b3.ID, b4.ID} {
		if seen[bookmark] != 1 {
			t.Errorf("bookmark %d returned %d times, want exactly once", bookmark, seen[bookmark])
		}
	}
}

func TestCreateBookmarkEmptyLinkStoredAsNull(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Empty Link Group")
	feed := mustCreateFeed(t, store, group.ID, "Empty Link Feed", "https://example.com/empty", "", "")
	item1 := mustCreateItem(t, store, feed.ID, "empty-1", "One", "", "c1", 100)
	item2 := mustCreateItem(t, store, feed.ID, "empty-2", "Two", "", "c2", 200)

	b1 := mustCreateBookmark(t, store, &item1.ID, &feed.ID, "", item1.Title, item1.Content, item1.PubDate, feed.Name)
	b2 := mustCreateBookmark(t, store, &item2.ID, &feed.ID, "", item2.Title, item2.Content, item2.PubDate, feed.Name)
	if b1.Link != "" || b2.Link != "" {
		t.Fatalf("expected read link to be empty string, got %q / %q", b1.Link, b2.Link)
	}
	if b1.ID == b2.ID {
		t.Fatal("linkless bookmarks for different items must be separate rows")
	}

	var nullCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM bookmarks WHERE link IS NULL`).Scan(&nullCount); err != nil {
		t.Fatalf("count NULL links: %v", err)
	}
	if nullCount != 2 {
		t.Fatalf("expected 2 NULL link rows, got %d", nullCount)
	}

	got, err := store.GetBookmark(b1.ID)
	if err != nil {
		t.Fatalf("GetBookmark() failed: %v", err)
	}
	if got.Link != "" {
		t.Fatalf("GetBookmark() link = %q, want empty string", got.Link)
	}
	listed, err := store.ListBookmarks(ListBookmarksParams{})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("expected 2 bookmarks, got %d", len(listed))
	}
	for _, b := range listed {
		if b.Link != "" {
			t.Errorf("ListBookmarks() link = %q, want empty string", b.Link)
		}
	}
}

func TestCreateBookmarkGuardsSameItemWithEmptyLink(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Guard Group")
	feed := mustCreateFeed(t, store, group.ID, "Guard Feed", "https://example.com/guard", "", "")
	item := mustCreateItem(t, store, feed.ID, "guard-1", "Title", "", "content", 100)

	first := mustCreateBookmark(t, store, &item.ID, &feed.ID, "", item.Title, item.Content, item.PubDate, feed.Name)
	second := mustCreateBookmark(t, store, &item.ID, &feed.ID, "", "Changed title", "changed", item.PubDate, feed.Name)
	if second.ID != first.ID {
		t.Fatalf("second bookmark id = %d, want existing id %d", second.ID, first.ID)
	}
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM bookmarks`).Scan(&count); err != nil {
		t.Fatalf("count bookmarks: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 bookmark for the item, got %d", count)
	}
}

func TestFindBookmarkForItemIdentity(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Identity Group")
	feed := mustCreateFeed(t, store, group.ID, "Identity Feed", "https://example.com/identity", "", "")
	sharedLink := "https://example.com/shared"
	itemA := mustCreateItem(t, store, feed.ID, "shared-a", "Shared A", sharedLink, "c", 100)
	itemB := mustCreateItem(t, store, feed.ID, "shared-b", "Shared B", sharedLink, "c", 110)
	itemEmptyA := mustCreateItem(t, store, feed.ID, "empty-a", "Empty A", "", "c", 120)
	itemEmptyB := mustCreateItem(t, store, feed.ID, "empty-b", "Empty B", "", "c", 130)

	shared := mustCreateBookmark(t, store, &itemA.ID, &feed.ID, sharedLink, itemA.Title, itemA.Content, itemA.PubDate, feed.Name)
	empty := mustCreateBookmark(t, store, &itemEmptyA.ID, &feed.ID, "", itemEmptyA.Title, itemEmptyA.Content, itemEmptyA.PubDate, feed.Name)

	for _, tc := range []struct {
		name   string
		itemID *int64
		link   string
		wantID int64
	}{
		{name: "item id match", itemID: &itemA.ID, link: "https://example.com/different", wantID: shared.ID},
		{name: "non-empty link match", itemID: &itemB.ID, link: sharedLink, wantID: shared.ID},
		{name: "link-only lookup", itemID: nil, link: sharedLink, wantID: shared.ID},
		{name: "empty link matches item id", itemID: &itemEmptyA.ID, link: "", wantID: empty.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.FindBookmarkForItem(tc.itemID, tc.link)
			if err != nil {
				t.Fatalf("FindBookmarkForItem() failed: %v", err)
			}
			if got.ID != tc.wantID {
				t.Fatalf("bookmark id = %d, want %d", got.ID, tc.wantID)
			}
		})
	}

	if _, err := store.FindBookmarkForItem(&itemEmptyB.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected empty link not to match another item's bookmark, got %v", err)
	}
	if _, err := store.FindBookmarkForItem(nil, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected empty link-only lookup to miss, got %v", err)
	}
}

func TestDeleteBookmarkForItemIdentity(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Delete Identity Group")
	feed := mustCreateFeed(t, store, group.ID, "Delete Identity Feed", "https://example.com/delete-identity", "", "")
	sharedLink := "https://example.com/shared-delete"
	sharedA := mustCreateItem(t, store, feed.ID, "del-shared-a", "Shared A", sharedLink, "c", 100)
	sharedB := mustCreateItem(t, store, feed.ID, "del-shared-b", "Shared B", sharedLink, "c", 110)
	emptyA := mustCreateItem(t, store, feed.ID, "del-empty-a", "Empty A", "", "c", 120)
	emptyB := mustCreateItem(t, store, feed.ID, "del-empty-b", "Empty B", "", "c", 130)

	mustCreateBookmark(t, store, &sharedA.ID, &feed.ID, sharedLink, sharedA.Title, sharedA.Content, sharedA.PubDate, feed.Name)
	emptyBookmarkA := mustCreateBookmark(t, store, &emptyA.ID, &feed.ID, "", emptyA.Title, emptyA.Content, emptyA.PubDate, feed.Name)
	emptyBookmarkB := mustCreateBookmark(t, store, &emptyB.ID, &feed.ID, "", emptyB.Title, emptyB.Content, emptyB.PubDate, feed.Name)

	if err := store.DeleteBookmarkForItem(sharedB.ID, sharedLink); err != nil {
		t.Fatalf("DeleteBookmarkForItem(shared) failed: %v", err)
	}
	if _, err := store.FindBookmarkForItem(nil, sharedLink); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected shared bookmark deleted, got %v", err)
	}

	if err := store.DeleteBookmarkForItem(emptyA.ID, ""); err != nil {
		t.Fatalf("DeleteBookmarkForItem(emptyA) failed: %v", err)
	}
	if _, err := store.GetBookmark(emptyBookmarkA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected emptyA bookmark deleted, got %v", err)
	}
	if _, err := store.GetBookmark(emptyBookmarkB.ID); err != nil {
		t.Fatalf("expected emptyB bookmark to remain: %v", err)
	}
	if _, err := store.FindBookmarkForItem(nil, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected empty link-only lookup to miss, got %v", err)
	}
}
