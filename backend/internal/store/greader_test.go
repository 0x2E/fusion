package store

import (
	"database/sql"
	"testing"
)

func setItemCreatedAt(t *testing.T, st *Store, itemID, createdAt int64) {
	t.Helper()
	if _, err := st.db.Exec(
		`UPDATE items SET created_at = :created_at WHERE id = :id`,
		sql.Named("created_at", createdAt),
		sql.Named("id", itemID),
	); err != nil {
		t.Fatalf("failed to set created_at: %v", err)
	}
}

func TestListGreaderItemRefs(t *testing.T) {
	st, _ := setupTestDB(t)
	defer closeStore(t, st)

	group := mustCreateGroup(t, st, "News")
	feed1 := mustCreateFeed(t, st, group.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "")
	feed2 := mustCreateFeed(t, st, group.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "")

	item1 := mustCreateItem(t, st, feed1.ID, "g1", "Item 1", "https://example.com/1", "c1", 100)
	item2 := mustCreateItem(t, st, feed1.ID, "g2", "Item 2", "https://example.com/2", "c2", 200)
	item3 := mustCreateItem(t, st, feed2.ID, "g3", "Item 3", "https://example.com/3", "c3", 300)

	// Arrival times: item1 oldest, item3 newest, deterministic regardless of
	// the unixepoch default.
	setItemCreatedAt(t, st, item1.ID, 1000)
	setItemCreatedAt(t, st, item2.ID, 2000)
	setItemCreatedAt(t, st, item3.ID, 3000)

	if err := st.UpdateItemUnread(item2.ID, false); err != nil {
		t.Fatalf("UpdateItemUnread() failed: %v", err)
	}

	t.Run("reading-list newest first", func(t *testing.T) {
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 3 {
			t.Fatalf("expected 3 refs, got %d", len(refs))
		}
		if refs[0].ID != item3.ID || refs[2].ID != item1.ID {
			t.Errorf("expected newest-first order, got %d,%d,%d", refs[0].ID, refs[1].ID, refs[2].ID)
		}
	})

	t.Run("ascending order with continuation", func(t *testing.T) {
		afterID := item1.ID
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{
			Ascending: true,
			AfterID:   &afterID,
			Limit:     10,
		})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 2 || refs[0].ID != item2.ID || refs[1].ID != item3.ID {
			t.Errorf("expected [item2,item3] after item1, got %v", refs)
		}
	})

	t.Run("descending continuation", func(t *testing.T) {
		afterID := item3.ID
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{AfterID: &afterID, Limit: 10})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 2 || refs[0].ID != item2.ID || refs[1].ID != item1.ID {
			t.Errorf("expected [item2,item1] before item3, got %v", refs)
		}
	})

	t.Run("filter by feed", func(t *testing.T) {
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{FeedID: &feed2.ID})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 1 || refs[0].ID != item3.ID {
			t.Errorf("expected only item3, got %v", refs)
		}
	})

	t.Run("filter by group", func(t *testing.T) {
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{GroupID: &group.ID})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 3 {
			t.Errorf("expected 3 refs in group, got %d", len(refs))
		}
	})

	t.Run("unread only", func(t *testing.T) {
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{UnreadOnly: true})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 2 {
			t.Errorf("expected 2 unread refs, got %d", len(refs))
		}
		for _, ref := range refs {
			if ref.ID == item2.ID {
				t.Errorf("item2 is read but returned as unread")
			}
		}
	})

	t.Run("ot bound uses created_at not pub_date", func(t *testing.T) {
		// item1 has pub_date 100 (ancient) but created_at 1000. An incremental
		// sync from ot=1500 must still exclude it, and one from ot=900 must
		// include it, proving the filter keys on arrival time.
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{SinceCreatedAt: 900})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 3 {
			t.Errorf("expected 3 refs since 900, got %d", len(refs))
		}

		refs, err = st.ListGreaderItemRefs(ListGreaderItemRefsParams{SinceCreatedAt: 1500})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 2 {
			t.Fatalf("expected 2 refs since 1500, got %d", len(refs))
		}
		if refs[0].ID == item1.ID || refs[1].ID == item1.ID {
			t.Errorf("item1 (created_at 1000) must be excluded by ot=1500 despite pub_date 100")
		}
	})

	t.Run("it bound", func(t *testing.T) {
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{UntilCreatedAt: 2000})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 2 {
			t.Errorf("expected 2 refs up to 2000, got %d", len(refs))
		}
	})

	t.Run("limit", func(t *testing.T) {
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{Limit: 2})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 2 {
			t.Errorf("expected 2 refs, got %d", len(refs))
		}
	})

	t.Run("starred stream", func(t *testing.T) {
		if _, err := st.CreateBookmark(&item2.ID, &feed1.ID, item2.Link, item2.Title, item2.Content, item2.PubDate, "Feed 1"); err != nil {
			t.Fatalf("CreateBookmark() failed: %v", err)
		}
		refs, err := st.ListGreaderItemRefs(ListGreaderItemRefsParams{Starred: true})
		if err != nil {
			t.Fatalf("ListGreaderItemRefs() failed: %v", err)
		}
		if len(refs) != 1 || refs[0].ID != item2.ID {
			t.Errorf("expected only starred item2, got %v", refs)
		}
	})
}

func TestNewestItemCreatedAtPerFeed(t *testing.T) {
	st, _ := setupTestDB(t)
	defer closeStore(t, st)

	group := mustCreateGroup(t, st, "News")
	feed1 := mustCreateFeed(t, st, group.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "")
	feed2 := mustCreateFeed(t, st, group.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "")

	item1 := mustCreateItem(t, st, feed1.ID, "g1", "Item 1", "https://example.com/1", "c1", 100)
	item2 := mustCreateItem(t, st, feed1.ID, "g2", "Item 2", "https://example.com/2", "c2", 200)
	item3 := mustCreateItem(t, st, feed2.ID, "g3", "Item 3", "https://example.com/3", "c3", 300)

	setItemCreatedAt(t, st, item1.ID, 1000)
	setItemCreatedAt(t, st, item2.ID, 5000)

	newest, err := st.NewestItemCreatedAtPerFeed()
	if err != nil {
		t.Fatalf("NewestItemCreatedAtPerFeed() failed: %v", err)
	}
	if newest[feed1.ID] != 5000 {
		t.Errorf("expected feed1 newest 5000, got %d", newest[feed1.ID])
	}
	if newest[feed2.ID] != item3.CreatedAt {
		t.Errorf("expected feed2 newest %d, got %d", item3.CreatedAt, newest[feed2.ID])
	}
}

func TestMarkAsReadBeforeCreatedAt(t *testing.T) {
	st, _ := setupTestDB(t)
	defer closeStore(t, st)

	group := mustCreateGroup(t, st, "News")
	group2 := mustCreateGroup(t, st, "Other")
	feed1 := mustCreateFeed(t, st, group.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "")
	feed2 := mustCreateFeed(t, st, group2.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "")

	item1 := mustCreateItem(t, st, feed1.ID, "g1", "Item 1", "https://example.com/1", "c1", 100)
	item2 := mustCreateItem(t, st, feed1.ID, "g2", "Item 2", "https://example.com/2", "c2", 200)
	item3 := mustCreateItem(t, st, feed2.ID, "g3", "Item 3", "https://example.com/3", "c3", 300)

	setItemCreatedAt(t, st, item1.ID, 1000)
	setItemCreatedAt(t, st, item2.ID, 2000)
	setItemCreatedAt(t, st, item3.ID, 3000)

	t.Run("mark all before created_at", func(t *testing.T) {
		if err := st.MarkAllAsReadBeforeCreatedAt(1500); err != nil {
			t.Fatalf("MarkAllAsReadBeforeCreatedAt() failed: %v", err)
		}
		got1, err := st.GetItem(item1.ID)
		if err != nil {
			t.Fatalf("GetItem() failed: %v", err)
		}
		if got1.Unread {
			t.Errorf("item1 (created_at 1000) should be read after cutoff 1500")
		}
		got2, _ := st.GetItem(item2.ID)
		if !got2.Unread {
			t.Errorf("item2 (created_at 2000) must stay unread after cutoff 1500")
		}
	})

	t.Run("mark feed before created_at", func(t *testing.T) {
		if err := st.MarkFeedAsReadBeforeCreatedAt(feed2.ID, 3000); err != nil {
			t.Fatalf("MarkFeedAsReadBeforeCreatedAt() failed: %v", err)
		}
		got3, _ := st.GetItem(item3.ID)
		if got3.Unread {
			t.Errorf("item3 should be read after feed cutoff")
		}
		got2, _ := st.GetItem(item2.ID)
		if !got2.Unread {
			t.Errorf("item2 belongs to another feed and must stay unread")
		}
	})

	t.Run("mark group before created_at", func(t *testing.T) {
		if err := st.MarkGroupAsReadBeforeCreatedAt(group.ID, 9999); err != nil {
			t.Fatalf("MarkGroupAsReadBeforeCreatedAt() failed: %v", err)
		}
		got2, _ := st.GetItem(item2.ID)
		if got2.Unread {
			t.Errorf("item2 should be read after group cutoff")
		}
		got3, _ := st.GetItem(item3.ID)
		if got3.Unread {
			t.Errorf("item3 belongs to another group and must stay read from the earlier call")
		}
	})
}
