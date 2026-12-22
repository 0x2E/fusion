package pull

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
)

type filterTestItem struct {
	GUID    string
	Title   string
	Link    string
	Content string
}

// filterTestFeed serves a mutable item list so a test can add articles
// between refreshes.
type filterTestFeed struct {
	mu    sync.Mutex
	items []filterTestItem
}

func (f *filterTestFeed) setItems(items ...filterTestItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = items
}

func (f *filterTestFeed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	items := append([]filterTestItem(nil), f.items...)
	f.mu.Unlock()

	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel>`)
	body.WriteString(`<title>Filter Feed</title><link>https://example.com</link>`)
	for _, item := range items {
		fmt.Fprintf(
			&body,
			`<item><guid>%s</guid><title>%s</title><link>%s</link><description>%s</description></item>`,
			item.GUID,
			item.Title,
			item.Link,
			item.Content,
		)
	}
	body.WriteString(`</channel></rss>`)

	w.Header().Set("Content-Type", "application/rss+xml")
	_, _ = fmt.Fprint(w, body.String())
}

func newFilterTestPuller(t *testing.T) (*Puller, *store.Store) {
	t.Helper()

	st, err := store.New(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})

	p := New(st, &config.Config{
		PullInterval:      1800,
		PullTimeout:       5,
		PullConcurrency:   1,
		PullMaxBackoff:    604800,
		AllowPrivateFeeds: true,
	})
	return p, st
}

func newFilterTestServer(t *testing.T, items ...filterTestItem) (*httptest.Server, *filterTestFeed) {
	t.Helper()

	feed := &filterTestFeed{}
	feed.setItems(items...)
	server := httptest.NewServer(feed)
	t.Cleanup(server.Close)
	return server, feed
}

func refreshFilterTestFeed(t *testing.T, p *Puller, feed *model.Feed) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.RefreshFeed(ctx, feed.ID); err != nil {
		t.Fatalf("refresh feed: %v", err)
	}
}

func listItemsByTitle(t *testing.T, st *store.Store, feedID int64) map[string]*model.Item {
	t.Helper()

	items, err := st.ListItems(store.ListItemsParams{FeedID: &feedID})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	byTitle := make(map[string]*model.Item, len(items))
	for _, item := range items {
		byTitle[item.Title] = item
	}
	return byTitle
}

func TestPullDropsFilteredItemsAndRestoresThemAfterRuleDelete(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, _ := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Rust nightly", Link: "https://example.com/1", Content: "c1"},
		filterTestItem{GUID: "g2", Title: "Go weekly", Link: "https://example.com/2", Content: "c2"},
	)
	feed, err := st.CreateFeed(1, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	rule, err := st.CreateFilterRule(nil, nil, "match", "rust", "drop")
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}

	refreshFilterTestFeed(t, p, feed)

	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 1 {
		t.Fatalf("expected 1 stored item, got %d: %+v", len(items), items)
	}
	if _, ok := items["Go weekly"]; !ok {
		t.Fatalf("expected the unfiltered item, got %+v", items)
	}

	if err := st.DeleteFilterRule(rule.ID); err != nil {
		t.Fatalf("delete rule: %v", err)
	}
	refreshFilterTestFeed(t, p, feed)

	items = listItemsByTitle(t, st, feed.ID)
	if len(items) != 2 {
		t.Fatalf("expected the dropped item to come back, got %d items: %+v", len(items), items)
	}
	if _, ok := items["Rust nightly"]; !ok {
		t.Fatalf("expected Rust nightly to be stored after the rule was deleted, got %+v", items)
	}
}

func TestPullReadRuleStoresItemsRead(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, _ := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Rust nightly", Link: "https://example.com/1", Content: "c1"},
		filterTestItem{GUID: "g2", Title: "Go weekly", Link: "https://example.com/2", Content: "c2"},
	)
	feed, err := st.CreateFeed(1, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	if _, err := st.CreateFilterRule(nil, nil, "match", "rust", "read"); err != nil {
		t.Fatalf("create rule: %v", err)
	}

	refreshFilterTestFeed(t, p, feed)

	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 2 {
		t.Fatalf("expected both items stored, got %d", len(items))
	}
	if items["Rust nightly"].Unread {
		t.Error("expected the matching item to be stored as read")
	}
	if !items["Go weekly"].Unread {
		t.Error("expected the non-matching item to stay unread")
	}
}

func TestPullBookmarkRuleBookmarksOnlyNewItems(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, feedServer := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Keep this", Link: "https://example.com/keep/1", Content: "c1"},
		filterTestItem{GUID: "g2", Title: "Skip this", Link: "https://example.com/skip/2", Content: "c2"},
	)
	feed, err := st.CreateFeed(1, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	if _, err := st.CreateFilterRule(nil, nil, "match", "keep", "bookmark"); err != nil {
		t.Fatalf("create rule: %v", err)
	}

	refreshFilterTestFeed(t, p, feed)

	bookmarks, err := st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("list bookmarks: %v", err)
	}
	if len(bookmarks) != 1 {
		t.Fatalf("expected 1 bookmark, got %d", len(bookmarks))
	}
	if bookmarks[0].Link != "https://example.com/keep/1" {
		t.Fatalf("bookmark link = %q", bookmarks[0].Link)
	}
	if bookmarks[0].ItemID == nil {
		t.Fatal("expected the bookmark to be linked to the inserted item")
	}

	feedServer.setItems(
		filterTestItem{GUID: "g1", Title: "Keep this", Link: "https://example.com/keep/1", Content: "c1"},
		filterTestItem{GUID: "g2", Title: "Skip this", Link: "https://example.com/skip/2", Content: "c2"},
		filterTestItem{GUID: "g3", Title: "Keep that too", Link: "https://example.com/keep/3", Content: "c3"},
	)
	refreshFilterTestFeed(t, p, feed)

	bookmarks, err = st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("list bookmarks: %v", err)
	}
	if len(bookmarks) != 2 {
		t.Fatalf("expected a bookmark for the new item only, got %d bookmarks", len(bookmarks))
	}
	links := map[string]bool{}
	for _, bookmark := range bookmarks {
		links[bookmark.Link] = true
	}
	if !links["https://example.com/keep/3"] {
		t.Fatalf("expected a bookmark for the newly inserted item, got %+v", links)
	}
}

func TestPullBookmarkRuleToleratesExistingBookmarkWithSameLink(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, _ := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Keep this", Link: "https://example.com/keep/1", Content: "c1"},
	)
	feed, err := st.CreateFeed(1, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	if _, err := st.CreateBookmark(nil, nil, "https://example.com/keep/1", "Old snapshot", "old", 1, "Old feed"); err != nil {
		t.Fatalf("create existing bookmark: %v", err)
	}
	if _, err := st.CreateFilterRule(nil, nil, "match", "keep", "bookmark"); err != nil {
		t.Fatalf("create rule: %v", err)
	}

	refreshFilterTestFeed(t, p, feed)

	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 1 {
		t.Fatalf("expected the item to be stored, got %d", len(items))
	}
	bookmarks, err := st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("list bookmarks: %v", err)
	}
	if len(bookmarks) != 1 {
		t.Fatalf("expected the existing bookmark to be kept without a duplicate, got %d", len(bookmarks))
	}
	if bookmarks[0].Title != "Old snapshot" {
		t.Fatalf("existing bookmark was overwritten: %+v", bookmarks[0])
	}
}

func TestPullBookmarkBeatsDrop(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, _ := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Rust nightly", Link: "https://example.com/1", Content: "c1"},
	)
	feed, err := st.CreateFeed(1, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	if _, err := st.CreateFilterRule(nil, nil, "match", "rust", "drop"); err != nil {
		t.Fatalf("create drop rule: %v", err)
	}
	if _, err := st.CreateFilterRule(nil, nil, "match", "nightly", "bookmark"); err != nil {
		t.Fatalf("create bookmark rule: %v", err)
	}

	refreshFilterTestFeed(t, p, feed)

	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 1 {
		t.Fatalf("expected bookmark to beat drop, got %d stored items", len(items))
	}
	bookmarks, err := st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("list bookmarks: %v", err)
	}
	if len(bookmarks) != 1 {
		t.Fatalf("expected 1 bookmark, got %d", len(bookmarks))
	}
}

func TestPullNeverTouchesAlreadyStoredItems(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, _ := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Rust nightly", Link: "https://example.com/1", Content: "c1"},
	)
	feed, err := st.CreateFeed(1, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	// First pull stores the item with no rules in place.
	refreshFilterTestFeed(t, p, feed)

	if _, err := st.CreateFilterRule(nil, nil, "match", "rust", "read"); err != nil {
		t.Fatalf("create read rule: %v", err)
	}
	if _, err := st.CreateFilterRule(nil, nil, "match", "rust", "drop"); err != nil {
		t.Fatalf("create drop rule: %v", err)
	}

	refreshFilterTestFeed(t, p, feed)

	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 1 {
		t.Fatalf("expected the already-stored item to survive a drop rule, got %d", len(items))
	}
	if !items["Rust nightly"].Unread {
		t.Fatal("expected the already-stored item to keep its unread state")
	}
}

func TestPullResolvesRuleScopeAtPullTime(t *testing.T) {
	p, st := newFilterTestPuller(t)
	server, feedServer := newFilterTestServer(t,
		filterTestItem{GUID: "g1", Title: "Rust nightly", Link: "https://example.com/1", Content: "c1"},
		filterTestItem{GUID: "g2", Title: "Go weekly", Link: "https://example.com/2", Content: "c2"},
	)

	groupA, err := st.CreateGroup("Group A")
	if err != nil {
		t.Fatalf("create group A: %v", err)
	}
	groupB, err := st.CreateGroup("Group B")
	if err != nil {
		t.Fatalf("create group B: %v", err)
	}
	feed, err := st.CreateFeed(groupA.ID, "Filter Feed", server.URL, "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	// A group-scoped drop rule filters the feed while it is in group A.
	if _, err := st.CreateFilterRule(nil, &groupA.ID, "match", "rust", "drop"); err != nil {
		t.Fatalf("create group rule: %v", err)
	}
	refreshFilterTestFeed(t, p, feed)

	items := listItemsByTitle(t, st, feed.ID)
	if len(items) != 1 {
		t.Fatalf("expected the group rule to drop Rust nightly, got %d items: %+v", len(items), items)
	}

	// Group scope is resolved at pull time: after the feed moves to group B the
	// group A rule no longer covers it, so the dropped article comes back.
	if err := st.UpdateFeed(feed.ID, store.UpdateFeedParams{GroupID: &groupB.ID}); err != nil {
		t.Fatalf("move feed: %v", err)
	}
	feedServer.setItems(
		filterTestItem{GUID: "g1", Title: "Rust nightly", Link: "https://example.com/1", Content: "c1"},
		filterTestItem{GUID: "g2", Title: "Go weekly", Link: "https://example.com/2", Content: "c2"},
		filterTestItem{GUID: "g3", Title: "Rust daily", Link: "https://example.com/3", Content: "c3"},
	)
	refreshFilterTestFeed(t, p, feed)

	items = listItemsByTitle(t, st, feed.ID)
	if len(items) != 3 {
		t.Fatalf("expected the old group rule to stop applying after the move, got %d items: %+v", len(items), items)
	}

	// A feed-scoped rule covers only this feed and only newly arriving items.
	if _, err := st.CreateFilterRule(&feed.ID, nil, "match", "go", "drop"); err != nil {
		t.Fatalf("create feed rule: %v", err)
	}
	feedServer.setItems(
		filterTestItem{GUID: "g2", Title: "Go weekly", Link: "https://example.com/2", Content: "c2"},
		filterTestItem{GUID: "g3", Title: "Rust daily", Link: "https://example.com/3", Content: "c3"},
		filterTestItem{GUID: "g4", Title: "Go monthly", Link: "https://example.com/4", Content: "c4"},
	)
	refreshFilterTestFeed(t, p, feed)

	items = listItemsByTitle(t, st, feed.ID)
	if len(items) != 3 {
		t.Fatalf("expected the new feed rule to drop only the new Go item, got %d items: %+v", len(items), items)
	}
	if _, ok := items["Go monthly"]; ok {
		t.Fatalf("expected Go monthly to be dropped: %+v", items)
	}
}
