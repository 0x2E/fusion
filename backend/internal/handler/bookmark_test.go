package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
)

func TestListBookmarksCursorPagination(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("G")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed: %v", err)
	}
	// created_at is non-decreasing across inserts and id is auto-increment, so
	// ORDER BY created_at DESC, id DESC is deterministic regardless of second
	// resolution: the page order is always [b3, b2, b1].
	b1, err := st.CreateBookmark(nil, &feed.ID, "https://example.com/1", "Bookmark 1", "c", 100, feed.Name)
	if err != nil {
		t.Fatalf("CreateBookmark 1: %v", err)
	}
	b2, err := st.CreateBookmark(nil, &feed.ID, "https://example.com/2", "Bookmark 2", "c", 100, feed.Name)
	if err != nil {
		t.Fatalf("CreateBookmark 2: %v", err)
	}
	b3, err := st.CreateBookmark(nil, &feed.ID, "https://example.com/3", "Bookmark 3", "c", 100, feed.Name)
	if err != nil {
		t.Fatalf("CreateBookmark 3: %v", err)
	}

	r := newTestRouter()
	r.GET("/api/bookmarks", h.listBookmarks)

	// First page: no cursor, expect the 2 newest bookmarks and a non-null next_cursor.
	w := performRequest(r, http.MethodGet, "/api/bookmarks?limit=2", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	var page struct {
		Data       []model.Bookmark `json:"data"`
		Total      int              `json:"total"`
		NextCursor *string          `json:"next_cursor"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 2 {
		t.Fatalf("expected 2 bookmarks on first page, got %d", len(page.Data))
	}
	if page.Data[0].ID != b3.ID || page.Data[1].ID != b2.ID {
		t.Errorf("expected first page [b3, b2], got ids [%d, %d]", page.Data[0].ID, page.Data[1].ID)
	}
	if page.Total != 3 {
		t.Errorf("expected total=3, got %d", page.Total)
	}
	if page.NextCursor == nil {
		t.Fatal("expected non-null next_cursor on a full first page")
	}
	last := page.Data[len(page.Data)-1]
	wantCursor := fmt.Sprintf("%d_%d", last.CreatedAt, last.ID)
	if *page.NextCursor != wantCursor {
		t.Errorf("expected next_cursor %q, got %q", wantCursor, *page.NextCursor)
	}

	// Second page: use the cursor, expect the remaining bookmark and a null next_cursor.
	w = performRequest(r, http.MethodGet, "/api/bookmarks?limit=2&before="+*page.NextCursor, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	page = struct {
		Data       []model.Bookmark `json:"data"`
		Total      int              `json:"total"`
		NextCursor *string          `json:"next_cursor"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != b1.ID {
		t.Errorf("expected second page [b1], got %+v", page.Data)
	}
	if page.NextCursor != nil {
		t.Errorf("expected null next_cursor on final page, got %q", *page.NextCursor)
	}
}

func TestListBookmarksCursorInvalidBefore(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.GET("/api/bookmarks", h.listBookmarks)

	w := performRequest(r, http.MethodGet, "/api/bookmarks?before=not-a-cursor", nil, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for malformed cursor, got %d", w.Code)
	}
}

func TestListBookmarksAscendingCursorPagination(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("G")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed: %v", err)
	}
	// created_at is non-decreasing across inserts and id is auto-increment, so
	// ascending order is deterministic: [b1, b2, b3].
	b1, err := st.CreateBookmark(nil, &feed.ID, "https://example.com/1", "Bookmark 1", "c", 100, feed.Name)
	if err != nil {
		t.Fatalf("CreateBookmark 1: %v", err)
	}
	b2, err := st.CreateBookmark(nil, &feed.ID, "https://example.com/2", "Bookmark 2", "c", 100, feed.Name)
	if err != nil {
		t.Fatalf("CreateBookmark 2: %v", err)
	}
	b3, err := st.CreateBookmark(nil, &feed.ID, "https://example.com/3", "Bookmark 3", "c", 100, feed.Name)
	if err != nil {
		t.Fatalf("CreateBookmark 3: %v", err)
	}

	r := newTestRouter()
	r.GET("/api/bookmarks", h.listBookmarks)

	w := performRequest(r, http.MethodGet, "/api/bookmarks?limit=2&direction=asc", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	var page struct {
		Data       []model.Bookmark `json:"data"`
		Total      int              `json:"total"`
		NextCursor *string          `json:"next_cursor"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 2 {
		t.Fatalf("expected 2 bookmarks on first page, got %d", len(page.Data))
	}
	if page.Data[0].ID != b1.ID || page.Data[1].ID != b2.ID {
		t.Errorf("expected first page [b1, b2], got ids [%d, %d]", page.Data[0].ID, page.Data[1].ID)
	}
	if page.NextCursor == nil {
		t.Fatal("expected non-null next_cursor on a full first page")
	}
	wantCursor := fmt.Sprintf("%d_%d", page.Data[1].CreatedAt, b2.ID)
	if *page.NextCursor != wantCursor {
		t.Errorf("expected next_cursor %q, got %q", wantCursor, *page.NextCursor)
	}

	w = performRequest(r, http.MethodGet, "/api/bookmarks?limit=2&direction=asc&before="+*page.NextCursor, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	page = struct {
		Data       []model.Bookmark `json:"data"`
		Total      int              `json:"total"`
		NextCursor *string          `json:"next_cursor"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != b3.ID {
		t.Errorf("expected second page [b3], got %+v", page.Data)
	}
	if page.NextCursor != nil {
		t.Errorf("expected null next_cursor on final page, got %q", *page.NextCursor)
	}
}

func TestListBookmarksInvalidDirection(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.GET("/api/bookmarks", h.listBookmarks)

	w := performRequest(r, http.MethodGet, "/api/bookmarks?direction=sideways", nil, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for unknown direction, got %d", w.Code)
	}
}

func postCreateBookmark(t *testing.T, r http.Handler, body any) (int, model.Bookmark) {
	t.Helper()
	w := performRequest(r, http.MethodPost, "/api/bookmarks", mustJSONBody(t, body), nil)
	var envelope struct {
		Data  model.Bookmark `json:"data"`
		Error string         `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode bookmark response: %v (body: %s)", err, w.Body.String())
	}
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected create bookmark status %d: %s", w.Code, w.Body.String())
	}
	return w.Code, envelope.Data
}

func TestCreateBookmarkDuplicateLinkReturnsExisting(t *testing.T) {
	h, st := newFeverTestHandler(t)

	feed1, err := st.CreateFeed(1, "Feed One", "https://example.com/feed-one.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed 1: %v", err)
	}
	feed2, err := st.CreateFeed(1, "Feed Two", "https://example.com/feed-two.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed 2: %v", err)
	}
	sharedLink := "https://example.com/shared-item"
	item1, err := createTestItem(t, st, feed1.ID, "shared-1", "Original title", sharedLink, "original content", 100)
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed2.ID, "shared-2", "Second title", sharedLink, "second content", 200)
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}

	r := newTestRouter()
	r.POST("/api/bookmarks", h.createBookmark)

	code, created := postCreateBookmark(t, r, map[string]any{"item_id": item1.ID})
	if code != http.StatusOK {
		t.Fatalf("new bookmark status = %d, want 200", code)
	}
	if created.ItemID == nil || *created.ItemID != item1.ID || created.Title != "Original title" || created.Link != sharedLink {
		t.Fatalf("unexpected created bookmark: %+v", created)
	}

	code, existing := postCreateBookmark(t, r, map[string]any{"item_id": item2.ID})
	if code != http.StatusOK {
		t.Fatalf("duplicate-link bookmark status = %d, want 200", code)
	}
	if existing.ID != created.ID || existing.ItemID == nil || *existing.ItemID != item1.ID || existing.Title != "Original title" {
		t.Fatalf("expected the existing bookmark unchanged, got %+v", existing)
	}

	code, viaSnapshot := postCreateBookmark(t, r, map[string]any{
		"link":      sharedLink,
		"title":     "Snapshot title",
		"content":   "snapshot content",
		"feed_name": "Snapshot feed",
	})
	if code != http.StatusOK || viaSnapshot.ID != created.ID || viaSnapshot.Title != "Original title" {
		t.Fatalf("snapshot duplicate = status %d bookmark %+v, want existing %+v", code, viaSnapshot, created)
	}

	count, err := st.CountBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("CountBookmarks: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one bookmark for the shared link, got %d", count)
	}
}

func TestCreateBookmarkLinklessItemsUseItemIdentity(t *testing.T) {
	h, st := newFeverTestHandler(t)

	feed1, err := st.CreateFeed(1, "Feed One", "https://example.com/linkless-one.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed 1: %v", err)
	}
	feed2, err := st.CreateFeed(1, "Feed Two", "https://example.com/linkless-two.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed 2: %v", err)
	}
	item1, err := createTestItem(t, st, feed1.ID, "linkless-1", "Linkless One", "", "c1", 100)
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed2.ID, "linkless-2", "Linkless Two", "", "c2", 200)
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}

	r := newTestRouter()
	r.POST("/api/bookmarks", h.createBookmark)

	code, first := postCreateBookmark(t, r, map[string]any{"item_id": item1.ID})
	if code != http.StatusOK || first.Link != "" {
		t.Fatalf("first linkless bookmark = status %d, %+v", code, first)
	}

	code, again := postCreateBookmark(t, r, map[string]any{"item_id": item1.ID})
	if code != http.StatusOK || again.ID != first.ID {
		t.Fatalf("repeated linkless bookmark = status %d, %+v; want existing %+v", code, again, first)
	}

	code, second := postCreateBookmark(t, r, map[string]any{"item_id": item2.ID})
	if code != http.StatusOK || second.ID == first.ID || second.Link != "" {
		t.Fatalf("second linkless bookmark = status %d, %+v; want new bookmark", code, second)
	}

	bookmarks, err := st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("ListBookmarks: %v", err)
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
