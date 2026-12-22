package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/0x2E/fusion/internal/model"
	"github.com/gin-gonic/gin"
)

func TestMarkItemsBatchValidation(t *testing.T) {
	ids := make([]int64, maxBatchUpdateIDs+1)
	for i := range ids {
		ids[i] = int64(i + 1)
	}

	tests := []struct {
		name    string
		path    string
		handler gin.HandlerFunc
		body    any
	}{
		{name: "read rejects too many ids", path: "/api/items/-/read", handler: (&Handler{}).markItemsRead, body: gin.H{"ids": ids}},
		{name: "unread rejects empty ids", path: "/api/items/-/unread", handler: (&Handler{}).markItemsUnread, body: gin.H{"ids": []int64{}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestRouter()
			r.PATCH(tt.path, tt.handler)

			w := performRequest(
				r,
				http.MethodPatch,
				tt.path,
				mustJSONBody(t, tt.body),
				map[string]string{"Content-Type": "application/json"},
			)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d", w.Code)
			}
		})
	}
}

func TestListItemsCursorPagination(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("G")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed: %v", err)
	}
	// pub_dates descend so ordering is deterministic: item3 > item2 > item1.
	item1, err := createTestItem(t, st, feed.ID, "g1", "Item 1", "https://example.com/1", "c", 100)
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed.ID, "g2", "Item 2", "https://example.com/2", "c", 200)
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}
	item3, err := createTestItem(t, st, feed.ID, "g3", "Item 3", "https://example.com/3", "c", 300)
	if err != nil {
		t.Fatalf("CreateItem 3: %v", err)
	}

	r := newTestRouter()
	r.GET("/api/items", h.listItems)

	// First page: no cursor, expect the 2 newest items and a non-null next_cursor.
	w := performRequest(r, http.MethodGet, "/api/items?limit=2", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	var page struct {
		Data       []model.Item `json:"data"`
		Total      int          `json:"total"`
		NextCursor *string      `json:"next_cursor"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 2 {
		t.Fatalf("expected 2 items on first page, got %d", len(page.Data))
	}
	if page.Data[0].ID != item3.ID || page.Data[1].ID != item2.ID {
		t.Errorf("expected first page [item3, item2], got ids [%d, %d]", page.Data[0].ID, page.Data[1].ID)
	}
	if page.Total != 3 {
		t.Errorf("expected total=3, got %d", page.Total)
	}
	if page.NextCursor == nil {
		t.Fatal("expected non-null next_cursor on a full first page")
	}
	wantCursor := "200_" + strconv.FormatInt(item2.ID, 10)
	if *page.NextCursor != wantCursor {
		t.Errorf("expected next_cursor %q, got %q", wantCursor, *page.NextCursor)
	}

	// Second page: use the cursor, expect the remaining item and a null next_cursor.
	w = performRequest(r, http.MethodGet, "/api/items?limit=2&before="+*page.NextCursor, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	page = struct {
		Data       []model.Item `json:"data"`
		Total      int          `json:"total"`
		NextCursor *string      `json:"next_cursor"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != item1.ID {
		t.Errorf("expected second page [item1], got %+v", page.Data)
	}
	if page.NextCursor != nil {
		t.Errorf("expected null next_cursor on final page, got %q", *page.NextCursor)
	}
}

func TestListItemsCursorInvalidBefore(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.GET("/api/items", h.listItems)

	w := performRequest(r, http.MethodGet, "/api/items?before=not-a-cursor", nil, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for malformed cursor, got %d", w.Code)
	}
}

func TestListItemsCursorWithOrderByCreatedAt(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.GET("/api/items", h.listItems)

	w := performRequest(r, http.MethodGet, "/api/items?order_by=created_at&before=100_1", nil, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for before cursor with order_by=created_at, got %d", w.Code)
	}
}

func TestListItemsAscendingCursorPagination(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("G")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed: %v", err)
	}
	item1, err := createTestItem(t, st, feed.ID, "g1", "Item 1", "https://example.com/1", "c", 100)
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed.ID, "g2", "Item 2", "https://example.com/2", "c", 200)
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}
	item3, err := createTestItem(t, st, feed.ID, "g3", "Item 3", "https://example.com/3", "c", 300)
	if err != nil {
		t.Fatalf("CreateItem 3: %v", err)
	}

	r := newTestRouter()
	r.GET("/api/items", h.listItems)

	// First page: oldest two items, with a cursor pointing at the second one.
	w := performRequest(r, http.MethodGet, "/api/items?limit=2&direction=asc", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	var page struct {
		Data       []model.Item `json:"data"`
		Total      int          `json:"total"`
		NextCursor *string      `json:"next_cursor"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 2 {
		t.Fatalf("expected 2 items on first page, got %d", len(page.Data))
	}
	if page.Data[0].ID != item1.ID || page.Data[1].ID != item2.ID {
		t.Errorf("expected first page [item1, item2], got ids [%d, %d]", page.Data[0].ID, page.Data[1].ID)
	}
	if page.Total != 3 {
		t.Errorf("expected total=3, got %d", page.Total)
	}
	if page.NextCursor == nil {
		t.Fatal("expected non-null next_cursor on a full first page")
	}
	wantCursor := "200_" + strconv.FormatInt(item2.ID, 10)
	if *page.NextCursor != wantCursor {
		t.Errorf("expected next_cursor %q, got %q", wantCursor, *page.NextCursor)
	}

	// Second page: the client must keep direction=asc for the cursor to page forward.
	w = performRequest(r, http.MethodGet, "/api/items?limit=2&direction=asc&before="+*page.NextCursor, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d (body=%s)", w.Code, w.Body.String())
	}
	page = struct {
		Data       []model.Item `json:"data"`
		Total      int          `json:"total"`
		NextCursor *string      `json:"next_cursor"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != item3.ID {
		t.Errorf("expected second page [item3], got %+v", page.Data)
	}
	if page.NextCursor != nil {
		t.Errorf("expected null next_cursor on final page, got %q", *page.NextCursor)
	}
}

func TestListItemsInvalidDirection(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.GET("/api/items", h.listItems)

	w := performRequest(r, http.MethodGet, "/api/items?direction=sideways", nil, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for unknown direction, got %d", w.Code)
	}
}

func TestReadScopePreviewAndMark(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group1, err := st.CreateGroup("G1")
	if err != nil {
		t.Fatalf("CreateGroup G1: %v", err)
	}
	group2, err := st.CreateGroup("G2")
	if err != nil {
		t.Fatalf("CreateGroup G2: %v", err)
	}
	feed1, err := st.CreateFeed(group1.ID, "Feed 1", "https://example.com/feed1", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed 1: %v", err)
	}
	feed2, err := st.CreateFeed(group2.ID, "Feed 2", "https://example.com/feed2", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed 2: %v", err)
	}
	item1, err := createTestItem(t, st, feed1.ID, "g1", "Item 1", "https://example.com/1", "c", 100)
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed1.ID, "g2", "Item 2", "https://example.com/2", "c", 200)
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}
	item3, err := createTestItem(t, st, feed2.ID, "g3", "Item 3", "https://example.com/3", "c", 300)
	if err != nil {
		t.Fatalf("CreateItem 3: %v", err)
	}

	r := newTestRouter()
	r.GET("/api/items/-/read-scope", h.getReadScopeSummary)
	r.PATCH("/api/items/-/read-scope", h.markReadScope)

	type previewEnvelope struct {
		Data model.ReadScopeSummary `json:"data"`
	}
	getPreview := func(t *testing.T, query string) previewEnvelope {
		t.Helper()
		w := performRequest(r, http.MethodGet, "/api/items/-/read-scope"+query, nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d (body=%s)", query, w.Code, w.Body.String())
		}
		var envelope previewEnvelope
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		return envelope
	}

	// Feed scope, then add a newer item after the snapshot to prove the cutoff
	// keeps it unread.
	feedPreview := getPreview(t, "?feed_id="+strconv.FormatInt(feed1.ID, 10))
	if feedPreview.Data.Count != 2 || feedPreview.Data.Cutoff != item2.ID {
		t.Fatalf("expected feed preview count=2 cutoff=%d, got %+v", item2.ID, feedPreview.Data)
	}
	item4, err := createTestItem(t, st, feed1.ID, "g4", "Item 4", "https://example.com/4", "c", 400)
	if err != nil {
		t.Fatalf("CreateItem 4: %v", err)
	}

	w := performRequest(r, http.MethodPatch, "/api/items/-/read-scope",
		mustJSONBody(t, gin.H{"feed_id": feed1.ID, "cutoff": feedPreview.Data.Cutoff}),
		map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("PATCH feed scope: expected 204, got %d (body=%s)", w.Code, w.Body.String())
	}
	for _, id := range []int64{item1.ID, item2.ID} {
		item, err := st.GetItem(id)
		if err != nil {
			t.Fatalf("GetItem(%d): %v", id, err)
		}
		if item.Unread {
			t.Errorf("expected item %d within cutoff to be read", id)
		}
	}
	unread4, err := st.GetItem(item4.ID)
	if err != nil {
		t.Fatalf("GetItem(4): %v", err)
	}
	if !unread4.Unread {
		t.Error("expected item pulled after the snapshot to remain unread")
	}

	// Group scope only touches that group.
	groupPreview := getPreview(t, "?group_id="+strconv.FormatInt(group2.ID, 10))
	if groupPreview.Data.Count != 1 || groupPreview.Data.Cutoff != item3.ID {
		t.Fatalf("expected group preview count=1 cutoff=%d, got %+v", item3.ID, groupPreview.Data)
	}

	// Starred scope only counts unread bookmarked items, skipping orphan
	// bookmarks with no linked item.
	item3ID := item3.ID
	feed2ID := feed2.ID
	if _, err := st.CreateBookmark(&item3ID, &feed2ID, item3.Link, item3.Title, item3.Content, item3.PubDate, "Feed 2"); err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if _, err := st.CreateBookmark(nil, nil, "https://example.com/orphan", "Orphan", "Orphan", 500, "Old Feed"); err != nil {
		t.Fatalf("CreateBookmark orphan: %v", err)
	}
	starredPreview := getPreview(t, "?starred=true")
	if starredPreview.Data.Count != 1 || starredPreview.Data.Cutoff != item3.ID {
		t.Fatalf("expected starred preview count=1 cutoff=%d, got %+v", item3.ID, starredPreview.Data)
	}
	w = performRequest(r, http.MethodPatch, "/api/items/-/read-scope",
		mustJSONBody(t, gin.H{"starred": true, "cutoff": starredPreview.Data.Cutoff}),
		map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("PATCH starred scope: expected 204, got %d (body=%s)", w.Code, w.Body.String())
	}
	read3, err := st.GetItem(item3.ID)
	if err != nil {
		t.Fatalf("GetItem(3): %v", err)
	}
	if read3.Unread {
		t.Error("expected starred item to be read")
	}
	stillUnread4, err := st.GetItem(item4.ID)
	if err != nil {
		t.Fatalf("GetItem(4): %v", err)
	}
	if !stillUnread4.Unread {
		t.Error("expected unbookmarked item to remain unread")
	}
}

func TestReadScopeInvalidRequests(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("G")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("CreateFeed: %v", err)
	}
	item, err := createTestItem(t, st, feed.ID, "g1", "Item 1", "https://example.com/1", "c", 100)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	r := newTestRouter()
	r.GET("/api/items/-/read-scope", h.getReadScopeSummary)
	r.PATCH("/api/items/-/read-scope", h.markReadScope)

	previewTests := []struct {
		name  string
		query string
	}{
		{"both scopes", "?feed_id=" + strconv.FormatInt(feed.ID, 10) + "&group_id=" + strconv.FormatInt(group.ID, 10)},
		{"malformed feed id", "?feed_id=abc"},
		{"non-positive feed id", "?feed_id=0"},
		{"unknown feed", "?feed_id=999999"},
		{"unknown group", "?group_id=999999"},
		{"malformed starred", "?starred=maybe"},
	}
	for _, tt := range previewTests {
		t.Run("preview "+tt.name, func(t *testing.T) {
			w := performRequest(r, http.MethodGet, "/api/items/-/read-scope"+tt.query, nil, nil)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (body=%s)", w.Code, w.Body.String())
			}
		})
	}

	patchTests := []struct {
		name string
		body any
	}{
		{"both scopes", gin.H{"feed_id": feed.ID, "group_id": group.ID, "cutoff": item.ID}},
		{"missing cutoff", gin.H{"feed_id": feed.ID}},
		{"non-positive cutoff", gin.H{"feed_id": feed.ID, "cutoff": 0}},
		{"non-positive feed id", gin.H{"feed_id": 0, "cutoff": item.ID}},
		{"unknown feed", gin.H{"feed_id": 999999, "cutoff": item.ID}},
		{"unknown group", gin.H{"group_id": 999999, "cutoff": item.ID}},
	}
	for _, tt := range patchTests {
		t.Run("mark "+tt.name, func(t *testing.T) {
			w := performRequest(r, http.MethodPatch, "/api/items/-/read-scope",
				mustJSONBody(t, tt.body), map[string]string{"Content-Type": "application/json"})
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (body=%s)", w.Code, w.Body.String())
			}
		})
	}
}
