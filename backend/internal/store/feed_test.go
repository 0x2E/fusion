package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestListFeeds(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	// Create a group
	group := mustCreateGroup(t, store, "Test Group")

	// Test empty list
	feeds, err := store.ListFeeds()
	if err != nil {
		t.Fatalf("ListFeeds() failed: %v", err)
	}
	if len(feeds) != 0 {
		t.Errorf("expected 0 feeds, got %d", len(feeds))
	}

	// Create feeds
	f1 := mustCreateFeed(t, store, group.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "")
	f2 := mustCreateFeed(t, store, group.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "")

	// List feeds
	feeds, err = store.ListFeeds()
	if err != nil {
		t.Fatalf("ListFeeds() failed: %v", err)
	}

	if len(feeds) != 2 {
		t.Fatalf("expected 2 feeds, got %d", len(feeds))
	}

	if feeds[0].ID != f1.ID || feeds[1].ID != f2.ID {
		t.Error("feed IDs don't match")
	}

	if feeds[0].Suspended != false || feeds[1].Suspended != false {
		t.Error("expected suspended to be false by default")
	}
}

func TestGetFeed(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	created := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	// Get existing feed
	feed, err := store.GetFeed(created.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if feed.ID != created.ID || feed.Name != created.Name {
		t.Error("retrieved feed doesn't match created feed")
	}

	// Get non-existent feed
	_, err = store.GetFeed(99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-existent feed, got %v", err)
	}
}

func TestGetFeedByLink(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Tech")
	created := mustCreateFeed(t, store, group.ID, "Feed", "https://example.com/rss.xml", "https://example.com", "")

	feed, err := store.GetFeedByLink("https://example.com/rss.xml")
	if err != nil {
		t.Fatalf("GetFeedByLink() failed: %v", err)
	}
	if feed.ID != created.ID {
		t.Fatalf("expected feed %d, got %d", created.ID, feed.ID)
	}

	if _, err := store.GetFeedByLink("https://example.com/missing.xml"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown link, got %v", err)
	}
}

func TestGetFeedReturnsItemCounts(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	for i := 1; i <= 3; i++ {
		item := mustCreateItem(t, store, feed.ID, fmt.Sprintf("guid-%d", i), fmt.Sprintf("Item %d", i),
			fmt.Sprintf("https://example.com/item%d", i), "Content", time.Now().Unix())
		if i == 1 {
			if err := store.BatchUpdateItemsUnread([]int64{item.ID}, false); err != nil {
				t.Fatalf("BatchUpdateItemsUnread() failed: %v", err)
			}
		}
	}

	got, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}
	if got.UnreadCount != 2 || got.ItemCount != 3 {
		t.Errorf("GetFeed() counts = unread %d, items %d; want unread 2, items 3", got.UnreadCount, got.ItemCount)
	}

	// The client swaps a single-feed response into the cached list, so both
	// reads must report the same counts.
	feeds, err := store.ListFeeds()
	if err != nil {
		t.Fatalf("ListFeeds() failed: %v", err)
	}
	if len(feeds) != 1 {
		t.Fatalf("expected 1 feed, got %d", len(feeds))
	}
	if feeds[0].UnreadCount != got.UnreadCount || feeds[0].ItemCount != got.ItemCount {
		t.Errorf("ListFeeds() counts = unread %d, items %d; GetFeed() = unread %d, items %d",
			feeds[0].UnreadCount, feeds[0].ItemCount, got.UnreadCount, got.ItemCount)
	}
}

func TestCreateFeed(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")

	name := "New Feed"
	link := "https://example.com/feed"
	siteURL := "https://example.com"
	proxy := "http://proxy.example.com"

	feed := mustCreateFeed(t, store, group.ID, name, link, siteURL, proxy)

	if feed.Name != name || feed.Link != link || feed.SiteURL != siteURL || feed.Proxy != proxy {
		t.Error("feed fields don't match input")
	}

	if feed.Suspended != false {
		t.Error("expected suspended to default to false")
	}

	if feed.FetchState.ConsecutiveFailures != 0 {
		t.Error("expected consecutive_failures to default to 0")
	}

	if feed.ID == 0 || feed.CreatedAt == 0 || feed.UpdatedAt == 0 {
		t.Error("expected auto-populated fields to be set")
	}

	// Test UNIQUE constraint on link
	_, err := store.CreateFeed(group.ID, "Duplicate", link, siteURL, "", nil, false)
	if !errors.Is(err, ErrConflict) {
		t.Errorf("expected ErrConflict when creating duplicate feed link, got %v", err)
	}
}

func TestUpdateFeed(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group1 := mustCreateGroup(t, store, "Group 1")
	group2 := mustCreateGroup(t, store, "Group 2")
	feed := mustCreateFeed(t, store, group1.ID, "Original Feed", "https://example.com/feed", "https://example.com", "")

	// Update with partial params
	newName := "Updated Feed"
	newSiteURL := "https://updated.example.com"
	suspended := true

	params := UpdateFeedParams{
		Name:      &newName,
		SiteURL:   &newSiteURL,
		Suspended: &suspended,
		GroupID:   &group2.ID,
	}

	if err := store.UpdateFeed(feed.ID, params); err != nil {
		t.Fatalf("UpdateFeed() failed: %v", err)
	}

	updated, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated.Name != newName {
		t.Errorf("expected name %q, got %q", newName, updated.Name)
	}

	if updated.SiteURL != newSiteURL {
		t.Errorf("expected site_url %q, got %q", newSiteURL, updated.SiteURL)
	}

	if updated.Suspended != suspended {
		t.Errorf("expected suspended %v, got %v", suspended, updated.Suspended)
	}

	if updated.GroupID != group2.ID {
		t.Errorf("expected group_id %d, got %d", group2.ID, updated.GroupID)
	}

	// Test updating only one field (others should remain unchanged)
	anotherName := "Another Name"
	params2 := UpdateFeedParams{Name: &anotherName}

	if err := store.UpdateFeed(feed.ID, params2); err != nil {
		t.Fatalf("UpdateFeed() failed: %v", err)
	}

	updated2, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated2.Name != anotherName {
		t.Error("name was not updated")
	}

	if updated2.SiteURL != newSiteURL {
		t.Error("site_url should remain unchanged")
	}
}

func TestUpdateFeedLinkResetsFetchState(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Group")
	feed := mustCreateFeed(t, store, group.ID, "Feed", "https://example.com/feed.xml", "https://example.com", "")

	checkedAt := time.Now().Unix()
	if err := store.UpdateFeedFetchSuccess(feed.ID, UpdateFeedFetchSuccessParams{
		CheckedAt:    checkedAt,
		HTTPStatus:   200,
		ETag:         "etag-v1",
		LastModified: "Mon, 02 Jan 2006 15:04:05 GMT",
		NextCheckAt:  checkedAt + 3600,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchSuccess() failed: %v", err)
	}

	newLink := "https://example.com/new-feed.xml"
	if err := store.UpdateFeed(feed.ID, UpdateFeedParams{Link: &newLink}); err != nil {
		t.Fatalf("UpdateFeed() failed: %v", err)
	}

	updated, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated.Link != newLink {
		t.Fatalf("expected link %q, got %q", newLink, updated.Link)
	}
	if updated.FetchState.ETag != "" {
		t.Fatalf("expected etag to be reset, got %q", updated.FetchState.ETag)
	}
	if updated.FetchState.LastModified != "" {
		t.Fatalf("expected last_modified to be reset, got %q", updated.FetchState.LastModified)
	}
	if updated.FetchState.ConsecutiveFailures != 0 {
		t.Fatalf("expected consecutive_failures reset to 0, got %d", updated.FetchState.ConsecutiveFailures)
	}
}

func TestDeleteFeed(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	item := mustCreateItem(t, store, feed.ID, "guid-1", "Item 1", "https://example.com/item1", "Content 1", time.Now().Unix())
	bookmark := mustCreateBookmark(t, store, &item.ID, &item.FeedID, "https://example.com/item1", "Item 1", "Content 1", item.PubDate, "Test Feed")

	if err := store.DeleteFeed(feed.ID); err != nil {
		t.Fatalf("DeleteFeed() failed: %v", err)
	}

	_, err := store.GetFeed(feed.ID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after deletion, got %v", err)
	}

	_, err = store.GetItem(item.ID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for item after feed deletion, got %v", err)
	}

	updatedBookmark, err := store.GetBookmark(bookmark.ID)
	if err != nil {
		t.Fatalf("GetBookmark() failed: %v", err)
	}

	if updatedBookmark.ItemID != nil {
		t.Error("expected bookmark's item_id to be NULL after feed deletion")
	}
}

func TestUpdateFeedFetchSuccess(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	seedCheckedAt := time.Now().Unix()
	if err := store.UpdateFeedFetchSuccess(feed.ID, UpdateFeedFetchSuccessParams{
		CheckedAt:    seedCheckedAt,
		HTTPStatus:   200,
		CacheControl: "max-age=1800",
		ExpiresAt:    seedCheckedAt + 1800,
		NextCheckAt:  seedCheckedAt + 1800,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchSuccess() seed failed: %v", err)
	}

	if err := store.UpdateFeedFetchFailure(feed.ID, UpdateFeedFetchFailureParams{
		CheckedAt:       time.Now().Unix(),
		HTTPStatus:      500,
		LastError:       "test error",
		IntervalSeconds: 1800,
		MaxBackoff:      604800,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchFailure() failed: %v", err)
	}

	checkedAt := time.Now().Unix()
	nextCheckAt := time.Now().Add(30 * time.Minute).Unix()
	if err := store.UpdateFeedFetchSuccess(feed.ID, UpdateFeedFetchSuccessParams{
		CheckedAt:    checkedAt,
		HTTPStatus:   200,
		ETag:         "abc",
		LastModified: "Mon, 02 Jan 2006 15:04:05 GMT",
		CacheControl: "max-age=1800",
		ExpiresAt:    checkedAt + 1800,
		NextCheckAt:  nextCheckAt,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchSuccess() failed: %v", err)
	}

	updated, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated.FetchState.LastSuccessAt != checkedAt {
		t.Errorf("expected last_success_at %d, got %d", checkedAt, updated.FetchState.LastSuccessAt)
	}

	if updated.FetchState.LastError != "" {
		t.Error("expected last_error to be cleared")
	}

	if updated.FetchState.ConsecutiveFailures != 0 {
		t.Error("expected consecutive_failures to be cleared")
	}
	if updated.FetchState.LastErrorAt != 0 {
		t.Error("expected last_error_at to be cleared")
	}
	if updated.FetchState.ETag != "abc" {
		t.Errorf("expected etag abc, got %q", updated.FetchState.ETag)
	}
	if updated.FetchState.NextCheckAt != nextCheckAt {
		t.Errorf("expected next_check_at %d, got %d", nextCheckAt, updated.FetchState.NextCheckAt)
	}
}

func TestUpdateFeedFetchFailure(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	seedCheckedAt := time.Now().Unix()
	if err := store.UpdateFeedFetchSuccess(feed.ID, UpdateFeedFetchSuccessParams{
		CheckedAt:    seedCheckedAt,
		HTTPStatus:   200,
		CacheControl: "max-age=1800",
		ExpiresAt:    seedCheckedAt + 1800,
		NextCheckAt:  seedCheckedAt + 1800,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchSuccess() seed failed: %v", err)
	}

	errorMsg1 := "first error"
	firstCheckedAt := time.Now().Unix()
	if err := store.UpdateFeedFetchFailure(feed.ID, UpdateFeedFetchFailureParams{
		CheckedAt:       firstCheckedAt,
		HTTPStatus:      500,
		LastError:       errorMsg1,
		IntervalSeconds: 1800,
		MaxBackoff:      604800,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchFailure() failed: %v", err)
	}

	updated1, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated1.FetchState.LastError != errorMsg1 {
		t.Errorf("expected last_error %q, got %q", errorMsg1, updated1.FetchState.LastError)
	}

	if updated1.FetchState.ConsecutiveFailures != 1 {
		t.Errorf("expected consecutive_failures to be 1, got %d", updated1.FetchState.ConsecutiveFailures)
	}
	if updated1.FetchState.LastErrorAt == 0 {
		t.Error("expected last_error_at to be set after failure")
	}
	if updated1.FetchState.CacheControl != "max-age=1800" {
		t.Errorf("expected cache_control to remain from last success, got %q", updated1.FetchState.CacheControl)
	}
	if updated1.FetchState.ExpiresAt != seedCheckedAt+1800 {
		t.Errorf("expected expires_at to remain from last success, got %d", updated1.FetchState.ExpiresAt)
	}
	firstFailureAt := updated1.FetchState.LastErrorAt
	firstNextCheckAt := updated1.FetchState.NextCheckAt

	errorMsg2 := "second error"
	secondCheckedAt := time.Now().Unix()
	if err := store.UpdateFeedFetchFailure(feed.ID, UpdateFeedFetchFailureParams{
		CheckedAt:       secondCheckedAt,
		HTTPStatus:      502,
		LastError:       errorMsg2,
		IntervalSeconds: 1800,
		MaxBackoff:      604800,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchFailure() failed: %v", err)
	}

	updated2, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated2.FetchState.LastError != errorMsg2 {
		t.Errorf("expected last_error %q, got %q", errorMsg2, updated2.FetchState.LastError)
	}

	if updated2.FetchState.ConsecutiveFailures != 2 {
		t.Errorf("expected consecutive_failures to be 2, got %d", updated2.FetchState.ConsecutiveFailures)
	}
	if updated2.FetchState.LastErrorAt < firstFailureAt {
		t.Error("expected last_error_at to be monotonic")
	}
	if updated2.FetchState.CacheControl != "max-age=1800" {
		t.Errorf("expected cache_control to remain from last success, got %q", updated2.FetchState.CacheControl)
	}
	if updated2.FetchState.ExpiresAt != seedCheckedAt+1800 {
		t.Errorf("expected expires_at to remain from last success, got %d", updated2.FetchState.ExpiresAt)
	}
	if updated2.FetchState.NextCheckAt <= firstNextCheckAt {
		t.Error("expected next_check_at to increase with more failures")
	}
}

func TestUpdateFeedFetchFailureIgnoresFreshnessHeadersForScheduling(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	checkedAt := int64(1700000000)
	const (
		cacheControl = "max-age=86400"
		interval     = int64(60)
		maxBackoff   = int64(600)
	)

	// A previous success left far-future freshness headers behind. Honoring
	// them would push the retry out by a day.
	if err := store.UpdateFeedFetchSuccess(feed.ID, UpdateFeedFetchSuccessParams{
		CheckedAt:    checkedAt - 10,
		HTTPStatus:   200,
		CacheControl: cacheControl,
		ExpiresAt:    checkedAt + 7*86400,
		NextCheckAt:  checkedAt + 86400,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchSuccess() failed: %v", err)
	}
	seeded, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}
	if seeded.FetchState.CacheControl != cacheControl || seeded.FetchState.ExpiresAt != checkedAt+7*86400 {
		t.Fatalf("freshness headers were not seeded: %+v", seeded.FetchState)
	}

	if err := store.UpdateFeedFetchFailure(feed.ID, UpdateFeedFetchFailureParams{
		CheckedAt:       checkedAt,
		HTTPStatus:      500,
		LastError:       "upstream failure",
		RetryAfterUntil: 0,
		IntervalSeconds: interval,
		MaxBackoff:      maxBackoff,
	}); err != nil {
		t.Fatalf("UpdateFeedFetchFailure() failed: %v", err)
	}

	updated, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	// First failure: backoff = interval * 1.8 = 108s, and nothing else applies.
	if want := checkedAt + 108; updated.FetchState.NextCheckAt != want {
		t.Fatalf("next_check_at = %d, want %d (failure backoff only, headers ignored)", updated.FetchState.NextCheckAt, want)
	}
}

func TestUpdateFeedFetchFailureConcurrentIncrements(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", "https://example.com", "")

	checkedAt := time.Now().Unix()
	params := UpdateFeedFetchFailureParams{
		CheckedAt:       checkedAt,
		HTTPStatus:      500,
		LastError:       "concurrent error",
		IntervalSeconds: 1800,
		MaxBackoff:      604800,
	}

	var wg sync.WaitGroup
	var err1 error
	var err2 error
	wg.Add(2)
	go func() {
		defer wg.Done()
		err1 = store.UpdateFeedFetchFailure(feed.ID, params)
	}()
	go func() {
		defer wg.Done()
		err2 = store.UpdateFeedFetchFailure(feed.ID, params)
	}()
	wg.Wait()

	if err1 != nil {
		t.Fatalf("first UpdateFeedFetchFailure() failed: %v", err1)
	}
	if err2 != nil {
		t.Fatalf("second UpdateFeedFetchFailure() failed: %v", err2)
	}

	updated, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated.FetchState.ConsecutiveFailures != 2 {
		t.Fatalf("expected consecutive_failures=2 after concurrent failures, got %d", updated.FetchState.ConsecutiveFailures)
	}
}

func TestUpdateFeedSiteURLIfEmpty(t *testing.T) {
	tests := []struct {
		name           string
		initialSiteURL string
	}{
		{name: "empty", initialSiteURL: ""},
		{name: "whitespace", initialSiteURL: "   "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := setupTestDB(t)
			defer closeStore(t, store)

			group := mustCreateGroup(t, store, "Test Group")
			feed := mustCreateFeed(t, store, group.ID, "Test Feed", "https://example.com/feed", tt.initialSiteURL, "")

			firstSiteURL := "https://example.com"
			if err := store.UpdateFeedSiteURLIfEmpty(feed.ID, firstSiteURL); err != nil {
				t.Fatalf("UpdateFeedSiteURLIfEmpty() failed: %v", err)
			}

			updated, err := store.GetFeed(feed.ID)
			if err != nil {
				t.Fatalf("GetFeed() failed: %v", err)
			}
			if updated.SiteURL != firstSiteURL {
				t.Fatalf("expected site_url %q, got %q", firstSiteURL, updated.SiteURL)
			}

			secondSiteURL := "https://should-not-overwrite.example.com"
			if err := store.UpdateFeedSiteURLIfEmpty(feed.ID, secondSiteURL); err != nil {
				t.Fatalf("UpdateFeedSiteURLIfEmpty() second call failed: %v", err)
			}

			updated, err = store.GetFeed(feed.ID)
			if err != nil {
				t.Fatalf("GetFeed() failed: %v", err)
			}
			if updated.SiteURL != firstSiteURL {
				t.Fatalf("site_url should remain %q, got %q", firstSiteURL, updated.SiteURL)
			}
		})
	}
}

func TestUpdateFeedNoParamsDoesNothing(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")
	feed := mustCreateFeed(t, store, group.ID, "Original Feed", "https://example.com/feed", "https://example.com", "")

	if _, err := store.db.Exec(
		`UPDATE feeds SET updated_at = :updated_at WHERE id = :id`,
		sql.Named("updated_at", int64(1)),
		sql.Named("id", feed.ID),
	); err != nil {
		t.Fatalf("failed to force updated_at for test: %v", err)
	}

	if err := store.UpdateFeed(feed.ID, UpdateFeedParams{}); err != nil {
		t.Fatalf("UpdateFeed() failed: %v", err)
	}

	updated, err := store.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("GetFeed() failed: %v", err)
	}

	if updated.UpdatedAt != 1 {
		t.Errorf("expected updated_at to be unchanged, got %d", updated.UpdatedAt)
	}
}

func TestUpdateFeedNotFound(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	name := "Updated"
	err := store.UpdateFeed(99999, UpdateFeedParams{Name: &name})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestBatchCreateFeedsHandlesExistingAndInBatchDuplicates(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Batch Group")
	mustCreateFeed(t, store, group.ID, "Existing", "https://example.com/existing.xml", "", "")

	result, err := store.BatchCreateFeeds([]BatchCreateFeedsInput{
		{GroupID: group.ID, Name: "Dup Existing", Link: "https://example.com/existing.xml"},
		{GroupID: group.ID, Name: "Fresh 1", Link: "https://example.com/fresh1.xml"},
		{GroupID: group.ID, Name: "Dup In Batch", Link: "https://example.com/fresh1.xml"},
		{GroupID: group.ID, Name: "Fresh 2", Link: "https://example.com/fresh2.xml"},
	})
	if err != nil {
		t.Fatalf("BatchCreateFeeds() failed: %v", err)
	}

	if len(result.CreatedIDs) != 2 {
		t.Fatalf("expected 2 created IDs, got %d", len(result.CreatedIDs))
	}
	if len(result.Errors) != 2 {
		t.Fatalf("expected 2 duplicate errors, got %d (%v)", len(result.Errors), result.Errors)
	}

	feeds, err := store.ListFeeds()
	if err != nil {
		t.Fatalf("ListFeeds() failed: %v", err)
	}
	if len(feeds) != 3 {
		t.Fatalf("expected total 3 feeds (1 existing + 2 new), got %d", len(feeds))
	}
}

func TestUpdateFeedNameIfDefault(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Test Group")

	t.Run("backfills when name equals link", func(t *testing.T) {
		link := "https://example.com/feed1.xml"
		feed := mustCreateFeed(t, store, group.ID, link, link, "", "")
		if err := store.UpdateFeedNameIfDefault(feed.ID, "Tech Daily", link); err != nil {
			t.Fatalf("UpdateFeedNameIfDefault() failed: %v", err)
		}
		updated, err := store.GetFeed(feed.ID)
		if err != nil {
			t.Fatalf("GetFeed() failed: %v", err)
		}
		if updated.Name != "Tech Daily" {
			t.Fatalf("expected name %q, got %q", "Tech Daily", updated.Name)
		}
	})

	t.Run("backfills when name differs from link only by whitespace", func(t *testing.T) {
		link := "https://example.com/feed4.xml"
		feed := mustCreateFeed(t, store, group.ID, "  "+link+"  ", link, "", "")
		if err := store.UpdateFeedNameIfDefault(feed.ID, "Tech Daily", link); err != nil {
			t.Fatalf("UpdateFeedNameIfDefault() failed: %v", err)
		}
		updated, err := store.GetFeed(feed.ID)
		if err != nil {
			t.Fatalf("GetFeed() failed: %v", err)
		}
		if updated.Name != "Tech Daily" {
			t.Fatalf("expected name %q, got %q", "Tech Daily", updated.Name)
		}
	})

	t.Run("keeps custom name", func(t *testing.T) {
		link := "https://example.com/feed2.xml"
		feed := mustCreateFeed(t, store, group.ID, "My Custom Name", link, "", "")
		if err := store.UpdateFeedNameIfDefault(feed.ID, "Tech Daily", link); err != nil {
			t.Fatalf("UpdateFeedNameIfDefault() failed: %v", err)
		}
		updated, err := store.GetFeed(feed.ID)
		if err != nil {
			t.Fatalf("GetFeed() failed: %v", err)
		}
		if updated.Name != "My Custom Name" {
			t.Fatalf("expected name %q, got %q", "My Custom Name", updated.Name)
		}
	})

	t.Run("empty title is a no-op", func(t *testing.T) {
		link := "https://example.com/feed3.xml"
		feed := mustCreateFeed(t, store, group.ID, link, link, "", "")
		if err := store.UpdateFeedNameIfDefault(feed.ID, "  ", link); err != nil {
			t.Fatalf("UpdateFeedNameIfDefault() failed: %v", err)
		}
		updated, err := store.GetFeed(feed.ID)
		if err != nil {
			t.Fatalf("GetFeed() failed: %v", err)
		}
		if updated.Name != link {
			t.Fatalf("expected name %q, got %q", link, updated.Name)
		}
	})
}

func TestSearchFeeds(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	group := mustCreateGroup(t, store, "Search")
	golang := mustCreateFeed(t, store, group.ID, "Golang Weekly", "https://golang.example/feed.xml", "https://golang.example", "")
	rust := mustCreateFeed(t, store, group.ID, "Rust Blog", "https://rust.example/feed.xml", "", "")
	mustCreateFeed(t, store, group.ID, "Cooking", "https://golang-recipes.example/feed.xml", "", "")

	tests := []struct {
		name  string
		query string
		want  []int64 // feed IDs in result order
	}{
		{name: "substring of a name", query: "Weekly", want: []int64{golang.ID}},
		{name: "case insensitive", query: "rUsT", want: []int64{rust.ID}},
		{name: "matches several, ordered by id", query: "o", want: []int64{golang.ID, rust.ID, golang.ID + 2}},
		{name: "only the name is searched, not the link", query: "recipes", want: []int64{}},
		{name: "no match", query: "zzz", want: []int64{}},
		{name: "percent wildcard is treated literally", query: "%", want: []int64{}},
		{name: "underscore wildcard is treated literally", query: "_", want: []int64{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := store.SearchFeeds(tt.query)
			if err != nil {
				t.Fatalf("SearchFeeds(%q) failed: %v", tt.query, err)
			}
			if got == nil {
				t.Fatal("SearchFeeds returned nil, want a non-nil slice so the API renders []")
			}

			ids := make([]int64, 0, len(got))
			for _, f := range got {
				ids = append(ids, f.ID)
			}
			if fmt.Sprint(ids) != fmt.Sprint(tt.want) {
				t.Fatalf("SearchFeeds(%q) ids = %v, want %v", tt.query, ids, tt.want)
			}
		})
	}

	got, err := store.SearchFeeds("Golang")
	if err != nil || len(got) != 1 {
		t.Fatalf("SearchFeeds(Golang) = %v, %v, want exactly one result", got, err)
	}
	if got[0].Name != "Golang Weekly" || got[0].Link != "https://golang.example/feed.xml" || got[0].SiteURL != "https://golang.example" {
		t.Fatalf("result = %+v, want name, link and site_url populated", got[0])
	}
}
