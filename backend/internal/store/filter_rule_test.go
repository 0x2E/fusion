package store

import (
	"errors"
	"testing"

	"github.com/0x2E/fusion/internal/model"
)

func mustCreateFilterRule(t *testing.T, store *Store, feedID, groupID *int64, mode, pattern, action string) *model.FilterRule {
	t.Helper()

	rule, err := store.CreateFilterRule(feedID, groupID, mode, pattern, action)
	if err != nil {
		t.Fatalf("CreateFilterRule() failed: %v", err)
	}
	return rule
}

func TestFilterRuleCRUD(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	rules, err := store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules() failed: %v", err)
	}
	if len(rules) != 0 {
		t.Fatalf("expected no rules initially, got %d", len(rules))
	}

	all := mustCreateFilterRule(t, store, nil, nil, "match", "ai", "read")
	if all.ID == 0 || all.FeedID != nil || all.GroupID != nil {
		t.Fatalf("all-feeds rule not created correctly: %+v", all)
	}
	if all.CreatedAt == 0 || all.UpdatedAt == 0 {
		t.Fatalf("timestamps not set: %+v", all)
	}

	group := mustCreateGroup(t, store, "Rules Group")
	feed := mustCreateFeed(t, store, group.ID, "Rules Feed", "https://example.com/rules-feed", "", "")

	feedRule := mustCreateFilterRule(t, store, &feed.ID, nil, "not_match", "rust", "drop")
	if feedRule.FeedID == nil || *feedRule.FeedID != feed.ID || feedRule.GroupID != nil {
		t.Fatalf("feed rule scope wrong: %+v", feedRule)
	}

	groupRule := mustCreateFilterRule(t, store, nil, &group.ID, "match", "spam", "bookmark")
	if groupRule.GroupID == nil || *groupRule.GroupID != group.ID || groupRule.FeedID != nil {
		t.Fatalf("group rule scope wrong: %+v", groupRule)
	}

	rules, err = store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules() failed: %v", err)
	}
	if len(rules) != 3 {
		t.Fatalf("expected 3 rules, got %d", len(rules))
	}
	for i, want := range []int64{all.ID, feedRule.ID, groupRule.ID} {
		if rules[i].ID != want {
			t.Errorf("rule %d id = %d, want %d (list must be ordered by id)", i, rules[i].ID, want)
		}
	}

	got, err := store.GetFilterRule(feedRule.ID)
	if err != nil {
		t.Fatalf("GetFilterRule() failed: %v", err)
	}
	if got.Pattern != "rust" || got.Mode != "not_match" || got.Action != "drop" {
		t.Fatalf("GetFilterRule() = %+v", got)
	}

	updated, err := store.UpdateFilterRule(feedRule.ID, nil, &group.ID, "match", "golang", "read")
	if err != nil {
		t.Fatalf("UpdateFilterRule() failed: %v", err)
	}
	if updated.FeedID != nil || updated.GroupID == nil || *updated.GroupID != group.ID {
		t.Fatalf("updated scope wrong: %+v", updated)
	}
	if updated.Mode != "match" || updated.Pattern != "golang" || updated.Action != "read" {
		t.Fatalf("updated fields wrong: %+v", updated)
	}

	if err := store.DeleteFilterRule(feedRule.ID); err != nil {
		t.Fatalf("DeleteFilterRule() failed: %v", err)
	}
	if _, err := store.GetFilterRule(feedRule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if err := store.DeleteFilterRule(feedRule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}

	if _, err := store.UpdateFilterRule(999999, nil, nil, "match", "x", "read"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound updating a missing rule, got %v", err)
	}
}

func TestFilterRuleRejectsBothScopeIDs(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Scope Group")
	feed := mustCreateFeed(t, store, group.ID, "Scope Feed", "https://example.com/scope-feed", "", "")

	if _, err := store.CreateFilterRule(&feed.ID, &group.ID, "match", "x", "read"); err == nil {
		t.Fatal("CreateFilterRule() accepted both feed_id and group_id")
	}

	rule := mustCreateFilterRule(t, store, nil, nil, "match", "x", "read")
	if _, err := store.UpdateFilterRule(rule.ID, &feed.ID, &group.ID, "match", "x", "read"); err == nil {
		t.Fatal("UpdateFilterRule() accepted both feed_id and group_id")
	}
}

func TestFilterRuleCascadeOnFeedDelete(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Cascade Group")
	feed := mustCreateFeed(t, store, group.ID, "Cascade Feed", "https://example.com/cascade-feed", "", "")
	other := mustCreateFeed(t, store, 1, "Other Feed", "https://example.com/other-feed", "", "")

	mustCreateFilterRule(t, store, &feed.ID, nil, "match", "drop-me", "drop")
	mustCreateFilterRule(t, store, &other.ID, nil, "match", "keep-me", "read")
	allRule := mustCreateFilterRule(t, store, nil, nil, "match", "all", "read")

	if err := store.DeleteFeed(feed.ID); err != nil {
		t.Fatalf("DeleteFeed() failed: %v", err)
	}

	rules, err := store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules() failed: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules after feed delete, got %d", len(rules))
	}
	for _, rule := range rules {
		if rule.FeedID != nil && *rule.FeedID == feed.ID {
			t.Fatalf("rule %d still references the deleted feed", rule.ID)
		}
	}
	if rules[0].FeedID == nil || *rules[0].FeedID != other.ID || rules[1].ID != allRule.ID {
		t.Fatalf("unexpected rules after feed delete: %+v", rules)
	}
}

func TestFilterRuleCascadeOnGroupDelete(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Deleted Group")
	groupRule := mustCreateFilterRule(t, store, nil, &group.ID, "match", "group", "read")
	allRule := mustCreateFilterRule(t, store, nil, nil, "match", "all", "read")

	if err := store.DeleteGroup(group.ID); err != nil {
		t.Fatalf("DeleteGroup() failed: %v", err)
	}

	rules, err := store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules() failed: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != allRule.ID {
		t.Fatalf("expected only the all-feeds rule to survive, got %+v (deleted %d)", rules, groupRule.ID)
	}
}

func TestForEachFilterScopeItem(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Scope Items Group")
	feedA := mustCreateFeed(t, store, group.ID, "Feed A", "https://example.com/scope-a", "", "")
	feedB := mustCreateFeed(t, store, 1, "Feed B", "https://example.com/scope-b", "", "")

	item1 := mustCreateItem(t, store, feedA.ID, "a-1", "A one", "https://example.com/a1", "content", 300)
	item2 := mustCreateItem(t, store, feedA.ID, "a-2", "A two", "https://example.com/a2", "content", 100)
	item3 := mustCreateItem(t, store, feedB.ID, "b-1", "B one", "https://example.com/b1", "content", 200)

	if err := store.BatchUpdateItemsUnread([]int64{item2.ID}, false); err != nil {
		t.Fatalf("BatchUpdateItemsUnread() failed: %v", err)
	}
	mustCreateBookmark(t, store, &item1.ID, &feedA.ID, item1.Link, item1.Title, item1.Content, item1.PubDate, feedA.Name)
	// A bookmark without an item association still keeps the unique link, which
	// is enough to make a later item with that link count as bookmarked.
	mustCreateBookmark(t, store, nil, nil, item2.Link, "Old snapshot", "old", 1, "Old feed")

	tests := []struct {
		name       string
		feedID     *int64
		groupID    *int64
		wantIDs    []int64
		wantUnread []bool
	}{
		{name: "feed scope", feedID: &feedA.ID, wantIDs: []int64{item1.ID, item2.ID}, wantUnread: []bool{true, false}},
		{name: "group scope", groupID: &group.ID, wantIDs: []int64{item1.ID, item2.ID}, wantUnread: []bool{true, false}},
		{name: "all feeds", wantIDs: []int64{item1.ID, item3.ID, item2.ID}, wantUnread: []bool{true, true, false}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := []*FilterScopeItem{}
			err := store.ForEachFilterScopeItem(tt.feedID, tt.groupID, func(item *FilterScopeItem) error {
				items = append(items, item)
				return nil
			})
			if err != nil {
				t.Fatalf("ForEachFilterScopeItem() failed: %v", err)
			}
			if len(items) != len(tt.wantIDs) {
				t.Fatalf("got %d items, want %d: %+v", len(items), len(tt.wantIDs), items)
			}
			for i, wantID := range tt.wantIDs {
				if items[i].ID != wantID {
					t.Errorf("item %d id = %d, want %d (ordering must be pub_date DESC)", i, items[i].ID, wantID)
				}
				if items[i].Unread != tt.wantUnread[i] {
					t.Errorf("item %d unread = %v, want %v", i, items[i].Unread, tt.wantUnread[i])
				}
			}
		})
	}

	feedItems := []*FilterScopeItem{}
	err := store.ForEachFilterScopeItem(&feedA.ID, nil, func(item *FilterScopeItem) error {
		feedItems = append(feedItems, item)
		return nil
	})
	if err != nil {
		t.Fatalf("ForEachFilterScopeItem() failed: %v", err)
	}
	if !feedItems[0].Bookmarked {
		t.Error("expected the bookmarked item to report Bookmarked=true")
	}
	if !feedItems[1].Bookmarked {
		t.Error("expected the item with an existing same-link bookmark to report Bookmarked=true")
	}
}

func TestForEachFilterScopeItemStopsOnCallbackError(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	feed := mustCreateFeed(t, store, 1, "Stream Feed", "https://example.com/stream", "", "")
	for _, spec := range []struct {
		guid string
		pub  int64
	}{
		{guid: "s-1", pub: 100},
		{guid: "s-2", pub: 200},
		{guid: "s-3", pub: 300},
	} {
		mustCreateItem(t, store, feed.ID, spec.guid, spec.guid, "https://example.com/"+spec.guid, "content", spec.pub)
	}

	stop := errors.New("stop scan")
	visited := 0
	err := store.ForEachFilterScopeItem(&feed.ID, nil, func(*FilterScopeItem) error {
		visited++
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("ForEachFilterScopeItem() error = %v, want %v", err, stop)
	}
	if visited != 1 {
		t.Fatalf("visited = %d, want 1: the callback error must stop the scan", visited)
	}

	// The early return must release the rows: a follow-up query on the same
	// store would fail or block if the connection stayed checked out.
	if _, err := store.ListFilterRules(); err != nil {
		t.Fatalf("query after early return failed: %v", err)
	}
}

func TestApplyFilterRuleRead(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Apply Read Group")
	feed := mustCreateFeed(t, store, group.ID, "Apply Read Feed", "https://example.com/apply-read", "", "")

	item1 := mustCreateItem(t, store, feed.ID, "r-1", "One", "https://example.com/r1", "c", 100)
	item2 := mustCreateItem(t, store, feed.ID, "r-2", "Two", "https://example.com/r2", "c", 200)
	item3 := mustCreateItem(t, store, feed.ID, "r-3", "Three", "https://example.com/r3", "c", 300)
	if err := store.BatchUpdateItemsUnread([]int64{item3.ID}, false); err != nil {
		t.Fatalf("BatchUpdateItemsUnread() failed: %v", err)
	}

	changed, err := store.ApplyFilterRuleRead([]int64{item1.ID, item2.ID, item3.ID})
	if err != nil {
		t.Fatalf("ApplyFilterRuleRead() failed: %v", err)
	}
	if changed != 2 {
		t.Fatalf("changed = %d, want 2 (already-read items are not counted)", changed)
	}

	for _, id := range []int64{item1.ID, item2.ID, item3.ID} {
		item, err := store.GetItem(id)
		if err != nil {
			t.Fatalf("GetItem(%d) failed: %v", id, err)
		}
		if item.Unread {
			t.Errorf("item %d still unread", id)
		}
	}

	changed, err = store.ApplyFilterRuleRead([]int64{item1.ID, item2.ID, item3.ID})
	if err != nil {
		t.Fatalf("second ApplyFilterRuleRead() failed: %v", err)
	}
	if changed != 0 {
		t.Fatalf("second changed = %d, want 0", changed)
	}

	changed, err = store.ApplyFilterRuleRead(nil)
	if err != nil || changed != 0 {
		t.Fatalf("ApplyFilterRuleRead(nil) = %d, %v; want 0, nil", changed, err)
	}
}

func TestApplyFilterRuleBookmark(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Apply Bookmark Group")
	feed := mustCreateFeed(t, store, group.ID, "Apply Bookmark Feed", "https://example.com/apply-bookmark", "", "")

	item1 := mustCreateItem(t, store, feed.ID, "bm-1", "New bookmark", "https://example.com/bm1", "content one", 100)
	item2 := mustCreateItem(t, store, feed.ID, "bm-2", "Already bookmarked", "https://example.com/bm2", "content two", 200)
	item3 := mustCreateItem(t, store, feed.ID, "bm-3", "Orphan link", "https://example.com/bm3", "content three", 300)

	mustCreateBookmark(t, store, &item2.ID, &feed.ID, item2.Link, item2.Title, item2.Content, item2.PubDate, feed.Name)
	// A bookmark that survives without item association keeps the same unique
	// link; applying must tolerate it instead of failing on the conflict.
	mustCreateBookmark(t, store, nil, nil, item3.Link, "Old snapshot", "old", 50, "Old feed")

	changed, err := store.ApplyFilterRuleBookmark([]int64{item1.ID, item2.ID, item3.ID})
	if err != nil {
		t.Fatalf("ApplyFilterRuleBookmark() failed: %v", err)
	}
	if changed != 1 {
		t.Fatalf("changed = %d, want 1", changed)
	}

	bookmarks, err := store.ListBookmarks(ListBookmarksParams{})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	if len(bookmarks) != 3 {
		t.Fatalf("expected 3 bookmarks, got %d", len(bookmarks))
	}

	var created bool
	for _, bookmark := range bookmarks {
		if bookmark.Link != item1.Link {
			continue
		}
		created = true
		if bookmark.ItemID == nil || *bookmark.ItemID != item1.ID {
			t.Errorf("bookmark item_id = %v, want %d", bookmark.ItemID, item1.ID)
		}
		if bookmark.FeedID == nil || *bookmark.FeedID != feed.ID {
			t.Errorf("bookmark feed_id = %v, want %d", bookmark.FeedID, feed.ID)
		}
		if bookmark.Title != item1.Title || bookmark.Content != item1.Content || bookmark.PubDate != item1.PubDate {
			t.Errorf("bookmark snapshot = %+v", bookmark)
		}
		if bookmark.FeedName != feed.Name {
			t.Errorf("bookmark feed_name = %q, want %q", bookmark.FeedName, feed.Name)
		}
	}
	if !created {
		t.Fatal("expected a bookmark snapshot for the applied item")
	}

	changed, err = store.ApplyFilterRuleBookmark([]int64{item1.ID, item2.ID, item3.ID})
	if err != nil {
		t.Fatalf("second ApplyFilterRuleBookmark() failed: %v", err)
	}
	if changed != 0 {
		t.Fatalf("second changed = %d, want 0", changed)
	}
}

func TestBatchCreateItemsIgnoreFilterOutcomes(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Batch Filter Group")
	feed := mustCreateFeed(t, store, group.ID, "Batch Filter Feed", "https://example.com/batch-filter", "", "")

	// An existing bookmark with the same link as one incoming item.
	if _, err := store.CreateBookmark(nil, nil, "https://example.com/batch/3", "Old", "old", 1, "Old feed"); err != nil {
		t.Fatalf("CreateBookmark() failed: %v", err)
	}
	// An already-stored item must never get the rule applied again.
	existing := mustCreateItem(t, store, feed.ID, "batch-0", "Existing", "https://example.com/batch/0", "c", 1)

	created, err := store.BatchCreateItemsIgnore(feed.ID, []BatchCreateItemInput{
		{GUID: "batch-1", Title: "Unread", Link: "https://example.com/batch/1", Content: "c1", PubDate: 10},
		{GUID: "batch-2", Title: "Read", Link: "https://example.com/batch/2", Content: "c2", PubDate: 20, Read: true},
		{GUID: "batch-3", Title: "Bookmark conflict", Link: "https://example.com/batch/3", Content: "c3", PubDate: 30, Bookmark: true},
		{GUID: "batch-4", Title: "Bookmark", Link: "https://example.com/batch/4", Content: "c4", PubDate: 40, Bookmark: true},
		{GUID: existing.GUID, Title: "Existing", Link: existing.Link, Content: "c0", PubDate: 1, Bookmark: true},
	})
	if err != nil {
		t.Fatalf("BatchCreateItemsIgnore() failed: %v", err)
	}
	if created != 4 {
		t.Fatalf("created = %d, want 4", created)
	}

	items, err := store.ListItems(ListItemsParams{FeedID: &feed.ID})
	if err != nil {
		t.Fatalf("ListItems() failed: %v", err)
	}
	byGUID := make(map[string]*model.Item, len(items))
	for _, item := range items {
		byGUID[item.GUID] = item
	}
	if !byGUID["batch-1"].Unread {
		t.Error("batch-1 should be unread")
	}
	if byGUID["batch-2"].Unread {
		t.Error("batch-2 should be read")
	}

	bookmarks, err := store.ListBookmarks(ListBookmarksParams{})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	if len(bookmarks) != 2 {
		t.Fatalf("expected 2 bookmarks, got %d", len(bookmarks))
	}
	for _, bookmark := range bookmarks {
		switch bookmark.Link {
		case "https://example.com/batch/3":
			if bookmark.Title != "Old" {
				t.Errorf("existing bookmark was overwritten: %+v", bookmark)
			}
		case "https://example.com/batch/4":
			if bookmark.ItemID == nil || *bookmark.ItemID != byGUID["batch-4"].ID {
				t.Errorf("batch-4 bookmark item_id = %v, want %d", bookmark.ItemID, byGUID["batch-4"].ID)
			}
			if bookmark.FeedName != feed.Name {
				t.Errorf("batch-4 bookmark feed_name = %q, want %q", bookmark.FeedName, feed.Name)
			}
		default:
			t.Errorf("unexpected bookmark for link %q (existing item must not gain one)", bookmark.Link)
		}
	}
}

const (
	testFetchETag         = `"etag-v1"`
	testFetchLastModified = "Mon, 02 Jan 2006 15:04:05 GMT"
)

func mustSetFeedValidators(t *testing.T, store *Store, feedID, nextCheckAt int64) {
	t.Helper()

	err := store.UpdateFeedFetchSuccess(feedID, UpdateFeedFetchSuccessParams{
		CheckedAt:    1000,
		HTTPStatus:   200,
		ETag:         testFetchETag,
		LastModified: testFetchLastModified,
		NextCheckAt:  nextCheckAt,
	})
	if err != nil {
		t.Fatalf("UpdateFeedFetchSuccess(%d) failed: %v", feedID, err)
	}
}

func assertFeedValidators(t *testing.T, store *Store, feedID, wantNextCheckAt int64, wantCleared bool) {
	t.Helper()

	feed, err := store.GetFeed(feedID)
	if err != nil {
		t.Fatalf("GetFeed(%d) failed: %v", feedID, err)
	}
	if feed.FetchState.NextCheckAt != wantNextCheckAt {
		t.Errorf("feed %d next_check_at = %d, want %d (must stay untouched)", feedID, feed.FetchState.NextCheckAt, wantNextCheckAt)
	}
	if wantCleared {
		if feed.FetchState.ETag != "" || feed.FetchState.LastModified != "" {
			t.Errorf("feed %d validators = %q / %q, want cleared", feedID, feed.FetchState.ETag, feed.FetchState.LastModified)
		}
		return
	}
	if feed.FetchState.ETag != testFetchETag || feed.FetchState.LastModified != testFetchLastModified {
		t.Errorf("feed %d validators = %q / %q, want untouched", feedID, feed.FetchState.ETag, feed.FetchState.LastModified)
	}
}

type validatorScopeFixture struct {
	groupA *model.Group
	groupB *model.Group
	feedA  *model.Feed
	feedB  *model.Feed
	feedC  *model.Feed
}

// setupValidatorFixture creates two groups: feedA lives in groupA, feedB in
// groupB, feedC in the default group.
func setupValidatorFixture(t *testing.T, store *Store) validatorScopeFixture {
	t.Helper()

	groupA := mustCreateGroup(t, store, "Validators A")
	groupB := mustCreateGroup(t, store, "Validators B")
	feedA := mustCreateFeed(t, store, groupA.ID, "Feed A", "https://example.com/validators-a", "", "")
	feedB := mustCreateFeed(t, store, groupB.ID, "Feed B", "https://example.com/validators-b", "", "")
	feedC := mustCreateFeed(t, store, 1, "Feed C", "https://example.com/validators-c", "", "")

	mustSetFeedValidators(t, store, feedA.ID, 2001)
	mustSetFeedValidators(t, store, feedB.ID, 2002)
	mustSetFeedValidators(t, store, feedC.ID, 2003)

	return validatorScopeFixture{groupA: groupA, groupB: groupB, feedA: feedA, feedB: feedB, feedC: feedC}
}

func TestDeleteDropRuleClearsValidatorsInScope(t *testing.T) {
	tests := []struct {
		name       string
		ruleFeedID func(validatorScopeFixture) *int64
		ruleGroup  func(validatorScopeFixture) *int64
		wantA      bool
		wantB      bool
		wantC      bool
	}{
		{
			name:  "all feeds",
			wantA: true, wantB: true, wantC: true,
		},
		{
			name:      "group scope",
			ruleGroup: func(f validatorScopeFixture) *int64 { return &f.groupA.ID },
			wantA:     true,
		},
		{
			name:       "feed scope",
			ruleFeedID: func(f validatorScopeFixture) *int64 { return &f.feedB.ID },
			wantB:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := setupTestDB(t)
			defer closeStore(t, store)

			f := setupValidatorFixture(t, store)
			var ruleFeedID, ruleGroupID *int64
			if tt.ruleFeedID != nil {
				ruleFeedID = tt.ruleFeedID(f)
			}
			if tt.ruleGroup != nil {
				ruleGroupID = tt.ruleGroup(f)
			}
			rule := mustCreateFilterRule(t, store, ruleFeedID, ruleGroupID, "match", "rust", "drop")

			// Saving a drop rule must not change any fetch strategy by itself.
			assertFeedValidators(t, store, f.feedA.ID, 2001, false)
			assertFeedValidators(t, store, f.feedB.ID, 2002, false)
			assertFeedValidators(t, store, f.feedC.ID, 2003, false)

			if err := store.DeleteFilterRule(rule.ID); err != nil {
				t.Fatalf("DeleteFilterRule() failed: %v", err)
			}

			assertFeedValidators(t, store, f.feedA.ID, 2001, tt.wantA)
			assertFeedValidators(t, store, f.feedB.ID, 2002, tt.wantB)
			assertFeedValidators(t, store, f.feedC.ID, 2003, tt.wantC)
		})
	}
}

func TestDeleteNonDropRuleKeepsValidators(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	f := setupValidatorFixture(t, store)
	rule := mustCreateFilterRule(t, store, &f.feedA.ID, nil, "match", "rust", "read")

	if err := store.DeleteFilterRule(rule.ID); err != nil {
		t.Fatalf("DeleteFilterRule() failed: %v", err)
	}

	assertFeedValidators(t, store, f.feedA.ID, 2001, false)
	assertFeedValidators(t, store, f.feedB.ID, 2002, false)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)
}

func TestUpdateDropRuleClearsValidatorsInOldScope(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	f := setupValidatorFixture(t, store)
	rule := mustCreateFilterRule(t, store, nil, &f.groupA.ID, "match", "rust", "drop")
	assertFeedValidators(t, store, f.feedA.ID, 2001, false)
	assertFeedValidators(t, store, f.feedB.ID, 2002, false)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)

	// The old scope is group A; changing every field must still clear only the
	// feeds that were in it at update time.
	updated, err := store.UpdateFilterRule(rule.ID, nil, nil, "match", "go", "read")
	if err != nil {
		t.Fatalf("UpdateFilterRule() failed: %v", err)
	}
	if updated.GroupID != nil || updated.FeedID != nil || updated.Action != "read" {
		t.Fatalf("updated rule = %+v", updated)
	}

	assertFeedValidators(t, store, f.feedA.ID, 2001, true)
	assertFeedValidators(t, store, f.feedB.ID, 2002, false)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)
}

func TestUpdateNonDropRuleKeepsValidators(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	f := setupValidatorFixture(t, store)
	rule := mustCreateFilterRule(t, store, &f.feedA.ID, nil, "match", "rust", "read")

	if _, err := store.UpdateFilterRule(rule.ID, nil, &f.groupA.ID, "not_match", "spam", "bookmark"); err != nil {
		t.Fatalf("UpdateFilterRule() failed: %v", err)
	}

	assertFeedValidators(t, store, f.feedA.ID, 2001, false)
	assertFeedValidators(t, store, f.feedB.ID, 2002, false)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)
}

func TestDeleteGroupClearsValidatorsForDropRules(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	f := setupValidatorFixture(t, store)
	dropRule := mustCreateFilterRule(t, store, nil, &f.groupA.ID, "match", "rust", "drop")
	readRule := mustCreateFilterRule(t, store, nil, &f.groupB.ID, "match", "rust", "read")

	if err := store.DeleteGroup(f.groupA.ID); err != nil {
		t.Fatalf("DeleteGroup() failed: %v", err)
	}

	// The group's drop rule disappeared with the group, so its feed must fetch
	// the full body next time; other groups keep their conditional requests.
	assertFeedValidators(t, store, f.feedA.ID, 2001, true)
	assertFeedValidators(t, store, f.feedB.ID, 2002, false)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)

	rules, err := store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules() failed: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != readRule.ID {
		t.Fatalf("expected only the non-drop rule to survive the group delete, got %+v (dropped %d)", rules, dropRule.ID)
	}
}

func TestDeleteGroupKeepsValidatorsForNonDropRules(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	f := setupValidatorFixture(t, store)
	if _, err := store.CreateFilterRule(nil, &f.groupA.ID, "match", "rust", "read"); err != nil {
		t.Fatalf("create rule: %v", err)
	}

	if err := store.DeleteGroup(f.groupA.ID); err != nil {
		t.Fatalf("DeleteGroup() failed: %v", err)
	}

	assertFeedValidators(t, store, f.feedA.ID, 2001, false)
	assertFeedValidators(t, store, f.feedB.ID, 2002, false)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)
}

func TestDropRuleValidatorClearingUsesCurrentGroupMembership(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	f := setupValidatorFixture(t, store)
	rule := mustCreateFilterRule(t, store, nil, &f.groupA.ID, "match", "rust", "drop")

	// A feed that joins the group before the rule changes is part of the old
	// scope when it is updated.
	if err := store.UpdateFeed(f.feedB.ID, UpdateFeedParams{GroupID: &f.groupA.ID}); err != nil {
		t.Fatalf("move feed B into group A: %v", err)
	}
	if _, err := store.UpdateFilterRule(rule.ID, nil, &f.groupA.ID, "match", "go", "drop"); err != nil {
		t.Fatalf("UpdateFilterRule() failed: %v", err)
	}
	assertFeedValidators(t, store, f.feedA.ID, 2001, true)
	assertFeedValidators(t, store, f.feedB.ID, 2002, true)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)

	// A feed that leaves the group before the rule is deleted is no longer part
	// of its old scope, so deleting the rule must not touch it.
	mustSetFeedValidators(t, store, f.feedA.ID, 2001)
	mustSetFeedValidators(t, store, f.feedB.ID, 2002)
	if err := store.UpdateFeed(f.feedA.ID, UpdateFeedParams{GroupID: &f.groupB.ID}); err != nil {
		t.Fatalf("move feed A out of group A: %v", err)
	}
	if err := store.DeleteFilterRule(rule.ID); err != nil {
		t.Fatalf("DeleteFilterRule() failed: %v", err)
	}
	assertFeedValidators(t, store, f.feedA.ID, 2001, false)
	assertFeedValidators(t, store, f.feedB.ID, 2002, true)
	assertFeedValidators(t, store, f.feedC.ID, 2003, false)
}

func TestForEachFilterScopeItemEmptyLinkUsesItemIdentity(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	feed := mustCreateFeed(t, store, 1, "Empty Link Scope Feed", "https://example.com/empty-scope", "", "")
	itemA := mustCreateItem(t, store, feed.ID, "empty-scope-a", "Empty A", "", "c", 100)
	itemB := mustCreateItem(t, store, feed.ID, "empty-scope-b", "Empty B", "", "c", 200)
	mustCreateBookmark(t, store, &itemA.ID, &feed.ID, "", itemA.Title, itemA.Content, itemA.PubDate, feed.Name)

	bookmarked := map[int64]bool{}
	err := store.ForEachFilterScopeItem(&feed.ID, nil, func(item *FilterScopeItem) error {
		bookmarked[item.ID] = item.Bookmarked
		return nil
	})
	if err != nil {
		t.Fatalf("ForEachFilterScopeItem() failed: %v", err)
	}
	if !bookmarked[itemA.ID] {
		t.Error("expected the item with its own linkless bookmark to be bookmarked")
	}
	if bookmarked[itemB.ID] {
		t.Error("empty links must not match another item's bookmark")
	}
}

func TestApplyFilterRuleBookmarkLinklessItemsAreNotDuplicated(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	feed := mustCreateFeed(t, store, 1, "Linkless Apply Feed", "https://example.com/linkless-apply", "", "")
	itemA := mustCreateItem(t, store, feed.ID, "linkless-a", "Linkless A", "", "c", 100)
	itemB := mustCreateItem(t, store, feed.ID, "linkless-b", "Linkless B", "", "c", 200)

	changed, err := store.ApplyFilterRuleBookmark([]int64{itemA.ID, itemB.ID})
	if err != nil {
		t.Fatalf("ApplyFilterRuleBookmark() failed: %v", err)
	}
	if changed != 2 {
		t.Fatalf("changed = %d, want 2", changed)
	}

	changed, err = store.ApplyFilterRuleBookmark([]int64{itemA.ID, itemB.ID})
	if err != nil {
		t.Fatalf("second ApplyFilterRuleBookmark() failed: %v", err)
	}
	if changed != 0 {
		t.Fatalf("second changed = %d, want 0", changed)
	}

	bookmarks, err := store.ListBookmarks(ListBookmarksParams{})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	if len(bookmarks) != 2 {
		t.Fatalf("expected 2 linkless bookmarks, got %d", len(bookmarks))
	}
	for _, bookmark := range bookmarks {
		if bookmark.Link != "" {
			t.Errorf("bookmark link = %q, want empty string", bookmark.Link)
		}
	}
}

func TestBatchCreateItemsIgnoreLinklessBookmarks(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	feed := mustCreateFeed(t, store, 1, "Linkless Batch Feed", "https://example.com/linkless-batch", "", "")
	inputs := []BatchCreateItemInput{
		{GUID: "linkless-batch-a", Title: "Linkless A", Link: "", Content: "c", PubDate: 100, Bookmark: true},
		{GUID: "linkless-batch-b", Title: "Linkless B", Link: "", Content: "c", PubDate: 200, Bookmark: true},
	}
	created, err := store.BatchCreateItemsIgnore(feed.ID, inputs)
	if err != nil {
		t.Fatalf("BatchCreateItemsIgnore() failed: %v", err)
	}
	if created != 2 {
		t.Fatalf("created = %d, want 2", created)
	}

	created, err = store.BatchCreateItemsIgnore(feed.ID, inputs)
	if err != nil {
		t.Fatalf("second BatchCreateItemsIgnore() failed: %v", err)
	}
	if created != 0 {
		t.Fatalf("second created = %d, want 0", created)
	}

	bookmarks, err := store.ListBookmarks(ListBookmarksParams{})
	if err != nil {
		t.Fatalf("ListBookmarks() failed: %v", err)
	}
	if len(bookmarks) != 2 {
		t.Fatalf("expected 2 linkless bookmarks, got %d", len(bookmarks))
	}
	itemIDs := map[int64]bool{}
	for _, bookmark := range bookmarks {
		if bookmark.Link != "" {
			t.Errorf("bookmark link = %q, want empty string", bookmark.Link)
		}
		if bookmark.ItemID == nil {
			t.Fatal("expected bookmark to reference its item")
		}
		itemIDs[*bookmark.ItemID] = true
	}
	if len(itemIDs) != 2 {
		t.Fatalf("expected bookmarks to belong to both items, got %v", itemIDs)
	}
}
