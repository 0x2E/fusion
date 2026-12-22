package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/store"
)

type noopPuller struct{}

func (noopPuller) RefreshFeed(context.Context, int64) error { return nil }

func (noopPuller) RefreshAll(context.Context) (int, error) { return 0, nil }

func (noopPuller) Wake() {}

func newFeverTestHandler(t *testing.T) (*Handler, *store.Store) {
	t.Helper()

	return newTestHandler(t, &config.Config{Password: testPassword}, noopPuller{})
}

func feverRequestBody(apiKey string, extra url.Values) string {
	values := url.Values{
		"api":     {"1"},
		"api_key": {apiKey},
	}
	for key, vals := range extra {
		for _, val := range vals {
			values.Add(key, val)
		}
	}

	return values.Encode()
}

func TestFeverMultipartAuth(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")

	for _, tt := range []struct {
		name   string
		apiKey string
		want   float64
	}{
		{name: "correct key", apiKey: apiKey, want: 1},
		{name: "wrong key", apiKey: "wrong", want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body, contentType := multipartFormBody(t, url.Values{"api_key": {tt.apiKey}})
			w := performRequest(
				r,
				http.MethodPost,
				"/fever?api",
				body,
				map[string]string{"Content-Type": contentType},
			)
			if w.Code != http.StatusOK {
				t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
			}

			var payload map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if payload["auth"] != tt.want {
				t.Fatalf("expected auth=%v, got %#v", tt.want, payload["auth"])
			}
		})
	}
}

func TestFeverRejectsOversizedMultipartBody(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body, contentType := multipartFormBody(t, url.Values{
		"api_key": {apiKey},
		"big":     {strings.Repeat("x", maxRequestFormBytes+1)},
	})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api",
		body,
		map[string]string{"Content-Type": contentType},
	)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", w.Code)
	}
}

func TestFeverAuthFailure(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.POST("/fever", h.fever)

	w := performRequest(
		r,
		http.MethodPost,
		"/fever",
		strings.NewReader(feverRequestBody("wrong", nil)),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if payload["auth"] != float64(0) {
		t.Fatalf("expected auth=0, got %#v", payload["auth"])
	}
	if payload["api_version"] != float64(feverAPIVersion) {
		t.Fatalf("expected api_version=%d, got %#v", feverAPIVersion, payload["api_version"])
	}
}

func TestFeverReadAndMarkFlows(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	item, err := createTestItem(t, st, feed.ID, "guid-1", "Entry 1", "https://example.com/entry-1", "<p>Hello</p>", 1700000000)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")

	markSavedBody := feverRequestBody(apiKey, url.Values{
		"mark": {"item"},
		"id":   {strconv.FormatInt(item.ID, 10)},
		"as":   {"saved"},
	})
	w := performRequest(
		r,
		http.MethodPost,
		"/fever",
		strings.NewReader(markSavedBody),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 for mark saved, got %d", w.Code)
	}

	if _, err := st.FindBookmarkForItem(nil, item.Link); err != nil {
		t.Fatalf("expected bookmark to be created: %v", err)
	}

	markReadBody := feverRequestBody(apiKey, url.Values{
		"mark": {"item"},
		"id":   {strconv.FormatInt(item.ID, 10)},
		"as":   {"read"},
	})
	w = performRequest(
		r,
		http.MethodPost,
		"/fever",
		strings.NewReader(markReadBody),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 for mark read, got %d", w.Code)
	}

	updatedItem, err := st.GetItem(item.ID)
	if err != nil {
		t.Fatalf("get item: %v", err)
	}
	if updatedItem.Unread {
		t.Fatal("expected item to be marked as read")
	}

	listBody := feverRequestBody(apiKey, url.Values{
		"groups":          {"1"},
		"feeds":           {"1"},
		"items":           {"1"},
		"saved_item_ids":  {"1"},
		"unread_item_ids": {"1"},
	})
	w = performRequest(
		r,
		http.MethodPost,
		"/fever",
		strings.NewReader(listBody),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 for list request, got %d", w.Code)
	}

	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if payload["auth"] != float64(1) {
		t.Fatalf("expected auth=1, got %#v", payload["auth"])
	}

	expectedSavedIDs := strconv.FormatInt(item.ID, 10)
	if payload["saved_item_ids"] != expectedSavedIDs {
		t.Fatalf("expected saved_item_ids to be %q, got %#v", expectedSavedIDs, payload["saved_item_ids"])
	}
	if payload["unread_item_ids"] != "" {
		t.Fatalf("expected unread_item_ids to be empty, got %#v", payload["unread_item_ids"])
	}

	items, ok := payload["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("expected exactly one item, got %#v", payload["items"])
	}

	itemObj, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("expected item object, got %#v", items[0])
	}

	if itemObj["is_saved"] != float64(1) {
		t.Fatalf("expected is_saved=1, got %#v", itemObj["is_saved"])
	}
	if itemObj["is_read"] != float64(1) {
		t.Fatalf("expected is_read=1, got %#v", itemObj["is_read"])
	}
}

func TestFeverMarkSavedLinksExistingBookmarkToItem(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	item, err := createTestItem(t, st, feed.ID, "guid-2", "Entry 2", "https://example.com/entry-2", "<p>Hello 2</p>", 1700000001)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	if _, err := st.CreateBookmark(nil, nil, item.Link, "Old Snapshot", "<p>old</p>", item.PubDate, feed.Name); err != nil {
		t.Fatalf("create preexisting bookmark: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body := feverRequestBody(apiKey, url.Values{
		"mark": {"item"},
		"id":   {strconv.FormatInt(item.ID, 10)},
		"as":   {"saved"},
	})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	savedIDs, err := st.ListSavedItemIDs()
	if err != nil {
		t.Fatalf("list saved item ids: %v", err)
	}
	if len(savedIDs) != 1 || savedIDs[0] != item.ID {
		t.Fatalf("expected saved item ids to contain %d, got %#v", item.ID, savedIDs)
	}
}

func TestHasFeverFlag(t *testing.T) {
	form := url.Values{}

	if hasFeverFlag(form, "items") {
		t.Fatal("expected missing flag to be false")
	}

	form.Set("items", "")
	if !hasFeverFlag(form, "items") {
		t.Fatal("expected empty but present flag to be true")
	}

	falseValues := []string{"0", "false", "FALSE", "no", "off", "  false  "}
	for _, val := range falseValues {
		form.Set("items", val)
		if hasFeverFlag(form, "items") {
			t.Fatalf("expected value %q to be false", val)
		}
	}

	trueValues := []string{"1", "true", "yes", "on", "anything"}
	for _, val := range trueValues {
		form.Set("items", val)
		if !hasFeverFlag(form, "items") {
			t.Fatalf("expected value %q to be true", val)
		}
	}
}

func TestFeverFeedsIncludesFeedsGroups(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := st.CreateFeed(group.ID, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false); err != nil {
		t.Fatalf("create feed: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body := feverRequestBody(apiKey, url.Values{"feeds": {""}})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api&feeds",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	feedsGroups, ok := payload["feeds_groups"].([]any)
	if !ok || len(feedsGroups) == 0 {
		t.Fatalf("expected feeds_groups in feeds response, got %#v", payload["feeds_groups"])
	}
}

func TestFeverItemsWithMaxIDZeroReturnsRecentItems(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	if _, err := createTestItem(t, st, feed.ID, "guid-3", "Entry 3", "https://example.com/entry-3", "<p>Hello 3</p>", 1700000002); err != nil {
		t.Fatalf("create item: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body := feverRequestBody(apiKey, url.Values{"items": {""}, "max_id": {"0"}})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api&items&max_id=0",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	items, ok := payload["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("expected non-empty items, got %#v", payload["items"])
	}

	if payload["total_items"] != float64(1) {
		t.Fatalf("expected total_items=1, got %#v", payload["total_items"])
	}
}

func TestParseListFeverItemsParamsLimitsWithIDs(t *testing.T) {
	ids := make([]string, 0, 60)
	for i := 1; i <= 60; i++ {
		ids = append(ids, strconv.Itoa(i))
	}

	params, err := parseListFeverItemsParams(url.Values{"with_ids": {strings.Join(ids, ",")}})
	if err != nil {
		t.Fatalf("parse params: %v", err)
	}

	if len(params.WithIDs) != feverItemsLimit {
		t.Fatalf("expected with_ids length %d, got %d", feverItemsLimit, len(params.WithIDs))
	}
}

func TestFeverFaviconsHaveDataURI(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := st.CreateFeed(group.ID, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false); err != nil {
		t.Fatalf("create feed: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body := feverRequestBody(apiKey, url.Values{"favicons": {""}})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api&favicons",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	favicons, ok := payload["favicons"].([]any)
	if !ok || len(favicons) == 0 {
		t.Fatalf("expected favicons list, got %#v", payload["favicons"])
	}

	first, ok := favicons[0].(map[string]any)
	if !ok {
		t.Fatalf("expected favicon object, got %#v", favicons[0])
	}

	data, _ := first["data"].(string)
	if !strings.HasPrefix(data, "image/") || !strings.Contains(data, ";base64,") {
		t.Fatalf("expected favicon data URI, got %q", data)
	}
}

func TestFeverMarkFeedReadRespectsBefore(t *testing.T) {
	h, st := newFeverTestHandler(t)

	group, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	oldItem, err := createTestItem(t, st, feed.ID, "guid-old", "Old", "https://example.com/old", "<p>old</p>", 100)
	if err != nil {
		t.Fatalf("create old item: %v", err)
	}
	newItem, err := createTestItem(t, st, feed.ID, "guid-new", "New", "https://example.com/new", "<p>new</p>", 200)
	if err != nil {
		t.Fatalf("create new item: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body := feverRequestBody(apiKey, url.Values{
		"mark":   {"feed"},
		"as":     {"read"},
		"id":     {strconv.FormatInt(feed.ID, 10)},
		"before": {"150"},
	})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	updatedOld, err := st.GetItem(oldItem.ID)
	if err != nil {
		t.Fatalf("get old item: %v", err)
	}
	updatedNew, err := st.GetItem(newItem.ID)
	if err != nil {
		t.Fatalf("get new item: %v", err)
	}

	if updatedOld.Unread {
		t.Fatal("expected old item to be marked read")
	}
	if !updatedNew.Unread {
		t.Fatal("expected new item to remain unread")
	}
}

// parseFeverItemIDs accepts both repeated id= fields and comma-separated
// values; clients in the wild use either form.
func TestFeverMarkItemReadAcceptsRepeatedAndCSVIDs(t *testing.T) {
	tests := []struct {
		name string
		// ids builds the id form values from the three created item IDs.
		ids func(id [3]int64) []string
		// wantRead lists the indexes of the items expected to end up read.
		wantRead []int
	}{
		{
			name: "repeated id fields",
			ids: func(id [3]int64) []string {
				return []string{strconv.FormatInt(id[0], 10), strconv.FormatInt(id[1], 10)}
			},
			wantRead: []int{0, 1},
		},
		{
			name: "comma separated ids",
			ids: func(id [3]int64) []string {
				return []string{strconv.FormatInt(id[0], 10) + "," + strconv.FormatInt(id[1], 10)}
			},
			wantRead: []int{0, 1},
		},
		{
			name: "repeated fields mixed with csv",
			ids: func(id [3]int64) []string {
				return []string{strconv.FormatInt(id[0], 10), strconv.FormatInt(id[1], 10) + ", " + strconv.FormatInt(id[2], 10)}
			},
			wantRead: []int{0, 1, 2},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, st := newFeverTestHandler(t)

			feed, err := st.CreateFeed(1, "Fusion Feed", "https://example.com/rss.xml", "https://example.com", "", nil, false)
			if err != nil {
				t.Fatalf("create feed: %v", err)
			}
			var itemIDs [3]int64
			for i := range itemIDs {
				guid := "guid-" + strconv.Itoa(i)
				item, err := createTestItem(t, st, feed.ID, guid, "Entry "+guid, "https://example.com/"+guid, "<p>Hello</p>", int64(1700000000+i))
				if err != nil {
					t.Fatalf("create item %d: %v", i, err)
				}
				itemIDs[i] = item.ID
			}

			r := newTestRouter()
			r.POST("/fever", h.fever)

			w := performRequest(
				r,
				http.MethodPost,
				"/fever?api",
				strings.NewReader(feverRequestBody(deriveFeverAPIKey("fusion", testPassword), url.Values{
					"mark": {"item"},
					"as":   {"read"},
					"id":   tt.ids(itemIDs),
				})),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
			)
			if w.Code != http.StatusOK {
				t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
			}

			wantRead := map[int]bool{}
			for _, i := range tt.wantRead {
				wantRead[i] = true
			}
			for i, id := range itemIDs {
				item, err := st.GetItem(id)
				if err != nil {
					t.Fatalf("get item %d: %v", i, err)
				}
				if item.Unread == wantRead[i] {
					t.Errorf("item %d unread = %v, want %v", i, item.Unread, !wantRead[i])
				}
			}
		})
	}
}

func TestFeverMarkGroupAndAllReadRespectBefore(t *testing.T) {
	h, st := newFeverTestHandler(t)

	groupA, err := st.CreateGroup("Group A")
	if err != nil {
		t.Fatalf("create group A: %v", err)
	}
	groupB, err := st.CreateGroup("Group B")
	if err != nil {
		t.Fatalf("create group B: %v", err)
	}
	feedA, err := st.CreateFeed(groupA.ID, "Feed A", "https://example.com/a.xml", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("create feed A: %v", err)
	}
	feedB, err := st.CreateFeed(groupB.ID, "Feed B", "https://example.com/b.xml", "https://example.com", "", nil, false)
	if err != nil {
		t.Fatalf("create feed B: %v", err)
	}

	itemAOld, err := createTestItem(t, st, feedA.ID, "a-old", "A old", "https://example.com/a-old", "c", 100)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemANew, err := createTestItem(t, st, feedA.ID, "a-new", "A new", "https://example.com/a-new", "c", 200)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemBOld, err := createTestItem(t, st, feedB.ID, "b-old", "B old", "https://example.com/b-old", "c", 150)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemBNew, err := createTestItem(t, st, feedB.ID, "b-new", "B new", "https://example.com/b-new", "c", 250)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)
	apiKey := deriveFeverAPIKey("fusion", "secret")
	mark := func(values url.Values) {
		t.Helper()
		w := performRequest(
			r,
			http.MethodPost,
			"/fever?api",
			strings.NewReader(feverRequestBody(apiKey, values)),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		)
		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}
	}
	unread := func(id int64) bool {
		t.Helper()
		item, err := st.GetItem(id)
		if err != nil {
			t.Fatalf("get item %d: %v", id, err)
		}
		return item.Unread
	}

	// Marking one group read up to 150 only touches that group's old item.
	mark(url.Values{
		"mark":   {"group"},
		"as":     {"read"},
		"id":     {strconv.FormatInt(groupA.ID, 10)},
		"before": {"150"},
	})
	if unread(itemAOld.ID) {
		t.Fatal("expected group A old item to be marked read")
	}
	if !unread(itemANew.ID) {
		t.Fatal("expected group A new item to remain unread")
	}
	if !unread(itemBOld.ID) {
		t.Fatal("expected group B old item to remain unread")
	}

	// Group id 0 is Fever's "all feeds" scope.
	mark(url.Values{
		"mark":   {"group"},
		"as":     {"read"},
		"id":     {"0"},
		"before": {"175"},
	})
	if !unread(itemANew.ID) {
		t.Fatal("expected items after the before cutoff to remain unread")
	}
	if unread(itemBOld.ID) {
		t.Fatal("expected all-feed mark to read group B's old item")
	}
	if !unread(itemBNew.ID) {
		t.Fatal("expected group B new item to remain unread")
	}
}

func TestFeverItemsWithIDsFiltersRequestedItems(t *testing.T) {
	h, st := newFeverTestHandler(t)

	feed, err := st.CreateFeed(1, "Feed", "https://example.com/rss.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	first, err := createTestItem(t, st, feed.ID, "g1", "One", "https://example.com/1", "c1", 100)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	if _, err := createTestItem(t, st, feed.ID, "g2", "Two", "https://example.com/2", "c2", 200); err != nil {
		t.Fatalf("create item: %v", err)
	}
	third, err := createTestItem(t, st, feed.ID, "g3", "Three", "https://example.com/3", "c3", 300)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)
	apiKey := deriveFeverAPIKey("fusion", "secret")
	withIDs := strconv.FormatInt(first.ID, 10) + "," + strconv.FormatInt(third.ID, 10)

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api",
		strings.NewReader(feverRequestBody(apiKey, url.Values{"items": {""}, "with_ids": {withIDs}})),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var payload struct {
		Items []feverItem `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(payload.Items) != 2 {
		t.Fatalf("expected 2 items, got %d: %+v", len(payload.Items), payload.Items)
	}
	if payload.Items[0].ID != third.ID || payload.Items[1].ID != first.ID {
		t.Fatalf("expected items ordered newest first, got ids %d, %d", payload.Items[0].ID, payload.Items[1].ID)
	}

	w = performRequest(
		r,
		http.MethodPost,
		"/fever?api",
		strings.NewReader(feverRequestBody(apiKey, url.Values{"items": {""}, "with_ids": {"not-a-number"}})),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for invalid with_ids, got %d: %s", w.Code, w.Body.String())
	}
}

func TestFeverRejectsInvalidFeedMarkID(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.POST("/fever", h.fever)

	apiKey := deriveFeverAPIKey("fusion", "secret")
	body := feverRequestBody(apiKey, url.Values{
		"mark":   {"feed"},
		"as":     {"read"},
		"id":     {"0"},
		"before": {"100"},
	})

	w := performRequest(
		r,
		http.MethodPost,
		"/fever?api",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", w.Code)
	}
}

func TestFeverRateLimitsFailedAuth(t *testing.T) {
	h, _ := newFeverTestHandler(t)

	r := newTestRouter()
	r.POST("/fever", h.fever)

	for i := 0; i < 11; i++ {
		w := performRequest(
			r,
			http.MethodPost,
			"/fever?api",
			strings.NewReader(feverRequestBody("wrong", nil)),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		)

		if i < 10 {
			if w.Code != http.StatusOK {
				t.Fatalf("attempt %d: expected status 200, got %d", i+1, w.Code)
			}
			continue
		}

		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("attempt %d: expected status 429, got %d", i+1, w.Code)
		}
	}
}

func TestFeverGroupsAndFeedsShareFeedsGroups(t *testing.T) {
	h, st := newFeverTestHandler(t)

	tech, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	empty, err := st.CreateGroup("Empty")
	if err != nil {
		t.Fatalf("create empty group: %v", err)
	}
	defaultFeed, err := st.CreateFeed(1, "Default Feed", "https://example.com/default.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create default feed: %v", err)
	}
	techFeed1, err := st.CreateFeed(tech.ID, "Tech Feed 1", "https://example.com/tech1.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create tech feed 1: %v", err)
	}
	techFeed2, err := st.CreateFeed(tech.ID, "Tech Feed 2", "https://example.com/tech2.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create tech feed 2: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)
	apiKey := deriveFeverAPIKey("fusion", "secret")

	type feverListPayload struct {
		Groups      []feverGroup      `json:"groups"`
		Feeds       []feverFeed       `json:"feeds"`
		FeedsGroups []feverFeedsGroup `json:"feeds_groups"`
	}
	fetch := func(flags url.Values) feverListPayload {
		t.Helper()
		body := feverRequestBody(apiKey, flags)
		w := performRequest(
			r,
			http.MethodPost,
			"/fever?api",
			strings.NewReader(body),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		)
		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}
		var payload feverListPayload
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		return payload
	}

	wantGroups := []feverGroup{
		{ID: 1, Title: "Default"},
		{ID: tech.ID, Title: "Tech"},
		{ID: empty.ID, Title: "Empty"},
	}
	wantFeedsGroups := []feverFeedsGroup{
		{GroupID: 1, FeedIDs: strconv.FormatInt(defaultFeed.ID, 10)},
		{GroupID: tech.ID, FeedIDs: joinInt64CSV([]int64{techFeed1.ID, techFeed2.ID})},
		{GroupID: empty.ID, FeedIDs: ""},
	}

	both := fetch(url.Values{"groups": {"1"}, "feeds": {"1"}})
	groupsOnly := fetch(url.Values{"groups": {"1"}})
	feedsOnly := fetch(url.Values{"feeds": {"1"}})

	if !reflect.DeepEqual(both.Groups, wantGroups) {
		t.Errorf("groups&feeds groups = %+v, want %+v", both.Groups, wantGroups)
	}
	if !reflect.DeepEqual(groupsOnly.Groups, wantGroups) {
		t.Errorf("groups-only groups = %+v, want %+v", groupsOnly.Groups, wantGroups)
	}
	if !reflect.DeepEqual(both.FeedsGroups, wantFeedsGroups) {
		t.Errorf("groups&feeds feeds_groups = %+v, want %+v", both.FeedsGroups, wantFeedsGroups)
	}
	if !reflect.DeepEqual(groupsOnly.FeedsGroups, wantFeedsGroups) {
		t.Errorf("groups-only feeds_groups = %+v, want %+v", groupsOnly.FeedsGroups, wantFeedsGroups)
	}
	if !reflect.DeepEqual(feedsOnly.FeedsGroups, wantFeedsGroups) {
		t.Errorf("feeds-only feeds_groups = %+v, want %+v", feedsOnly.FeedsGroups, wantFeedsGroups)
	}
	if len(feedsOnly.Feeds) != 3 || !reflect.DeepEqual(both.Feeds, feedsOnly.Feeds) {
		t.Errorf("feeds&groups feeds = %+v, want %+v", both.Feeds, feedsOnly.Feeds)
	}
}

func TestFeverSavedLinklessItemsUseItemIdentity(t *testing.T) {
	h, st := newFeverTestHandler(t)

	feed, err := st.CreateFeed(1, "Linkless Feed", "https://example.com/linkless.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	item1, err := createTestItem(t, st, feed.ID, "linkless-1", "Linkless One", "", "c1", 100)
	if err != nil {
		t.Fatalf("create item 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed.ID, "linkless-2", "Linkless Two", "", "c2", 200)
	if err != nil {
		t.Fatalf("create item 2: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)
	apiKey := deriveFeverAPIKey("fusion", "secret")
	mark := func(itemID int64, as string) *httptest.ResponseRecorder {
		t.Helper()
		body := feverRequestBody(apiKey, url.Values{
			"mark": {"item"},
			"id":   {strconv.FormatInt(itemID, 10)},
			"as":   {as},
		})
		w := performRequest(
			r,
			http.MethodPost,
			"/fever?api",
			strings.NewReader(body),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		)
		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}
		return w
	}

	mark(item1.ID, "saved")
	mark(item1.ID, "saved")
	savedIDs, err := st.ListSavedItemIDs()
	if err != nil {
		t.Fatalf("list saved item ids: %v", err)
	}
	if !reflect.DeepEqual(savedIDs, []int64{item1.ID}) {
		t.Fatalf("saved ids after saving item1 twice = %v, want [%d]", savedIDs, item1.ID)
	}

	mark(item2.ID, "saved")
	savedIDs, err = st.ListSavedItemIDs()
	if err != nil {
		t.Fatalf("list saved item ids: %v", err)
	}
	if !reflect.DeepEqual(savedIDs, []int64{item1.ID, item2.ID}) {
		t.Fatalf("saved ids for two linkless items = %v, want [%d %d]", savedIDs, item1.ID, item2.ID)
	}
	bookmarks, err := st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("list bookmarks: %v", err)
	}
	if len(bookmarks) != 2 {
		t.Fatalf("expected 2 linkless bookmarks, got %d", len(bookmarks))
	}
	for _, bookmark := range bookmarks {
		if bookmark.Link != "" {
			t.Errorf("bookmark link = %q, want empty string", bookmark.Link)
		}
	}

	mark(item1.ID, "unsaved")
	savedIDs, err = st.ListSavedItemIDs()
	if err != nil {
		t.Fatalf("list saved item ids after unsave: %v", err)
	}
	if !reflect.DeepEqual(savedIDs, []int64{item2.ID}) {
		t.Fatalf("saved ids after unsaving item1 = %v, want [%d]", savedIDs, item2.ID)
	}
}

func TestFeverUnsaveSharedLinkDeletesSharedBookmark(t *testing.T) {
	h, st := newFeverTestHandler(t)

	feed, err := st.CreateFeed(1, "Shared Feed", "https://example.com/shared.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	sharedLink := "https://example.com/shared-entry"
	item1, err := createTestItem(t, st, feed.ID, "shared-1", "Shared One", sharedLink, "c1", 100)
	if err != nil {
		t.Fatalf("create item 1: %v", err)
	}
	item2, err := createTestItem(t, st, feed.ID, "shared-2", "Shared Two", sharedLink, "c2", 200)
	if err != nil {
		t.Fatalf("create item 2: %v", err)
	}

	r := newTestRouter()
	r.POST("/fever", h.fever)
	apiKey := deriveFeverAPIKey("fusion", "secret")
	mark := func(itemID int64, as string) {
		t.Helper()
		body := feverRequestBody(apiKey, url.Values{
			"mark": {"item"},
			"id":   {strconv.FormatInt(itemID, 10)},
			"as":   {as},
		})
		w := performRequest(
			r,
			http.MethodPost,
			"/fever?api",
			strings.NewReader(body),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		)
		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}
	}

	mark(item1.ID, "saved")
	mark(item2.ID, "saved")
	bookmarks, err := st.ListBookmarks(store.ListBookmarksParams{})
	if err != nil {
		t.Fatalf("list bookmarks: %v", err)
	}
	if len(bookmarks) != 1 {
		t.Fatalf("expected one shared-link bookmark, got %d", len(bookmarks))
	}

	mark(item1.ID, "unsaved")
	if _, err := st.FindBookmarkForItem(nil, sharedLink); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected unsaving either shared-link item to delete the shared bookmark, got %v", err)
	}
}

func TestParseFeverItemIDs(t *testing.T) {
	tests := []struct {
		name    string
		values  []string
		want    []int64
		wantErr bool
	}{
		{name: "single", values: []string{"7"}, want: []int64{7}},
		{name: "csv with spaces", values: []string{" 1, 2 ,3 "}, want: []int64{1, 2, 3}},
		{name: "repeated and csv", values: []string{"1", "2,3"}, want: []int64{1, 2, 3}},
		{name: "blank values are skipped", values: []string{"", "  ", "4"}, want: []int64{4}},
		{name: "empty csv segments are skipped", values: []string{"1,,2,"}, want: []int64{1, 2}},
		{name: "no values", values: nil, wantErr: true},
		{name: "only blanks", values: []string{"", " "}, wantErr: true},
		{name: "only commas", values: []string{",,"}, wantErr: true},
		{name: "zero", values: []string{"0"}, wantErr: true},
		{name: "negative", values: []string{"-3"}, wantErr: true},
		{name: "one bad id poisons the list", values: []string{"1,0,2"}, wantErr: true},
		{name: "not a number", values: []string{"abc"}, wantErr: true},
		{name: "float", values: []string{"1.5"}, wantErr: true},
		{name: "overflow", values: []string{"99999999999999999999"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFeverItemIDs(tt.values)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseFeverItemIDs(%q) error = %v, wantErr %v", tt.values, err, tt.wantErr)
			}
			if tt.wantErr {
				if got != nil {
					t.Fatalf("parseFeverItemIDs(%q) = %v on error, want nil", tt.values, got)
				}
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseFeverItemIDs(%q) = %v, want %v", tt.values, got, tt.want)
			}
		})
	}
}

func FuzzParseFeverItemIDs(f *testing.F) {
	for _, seed := range [][2]string{
		{"1", ""},
		{"1,2,3", "4"},
		{" 5 , 6 ", ",,"},
		{"0", "1"},
		{"-1", ""},
		{"9223372036854775807", "9223372036854775808"},
		{"1e3", "0x10"},
		{"", ""},
		{"\x00", "1,\xff"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, a, b string) {
		ids, err := parseFeverItemIDs([]string{a, b})
		if err != nil {
			if ids != nil {
				t.Fatalf("returned %v alongside error %v", ids, err)
			}
			return
		}
		if len(ids) == 0 {
			t.Fatal("success must return at least one id")
		}
		for _, id := range ids {
			if id <= 0 {
				t.Fatalf("non-positive id %d accepted from %q, %q", id, a, b)
			}
		}
	})
}
