package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/0x2E/feedfinder"
	"github.com/0x2E/fusion/internal/model"
	"github.com/gin-gonic/gin"
)

// Both single-feed endpoints back the client-side feed cache after an edit, so
// they must carry the same item counts as the list endpoint.
func TestFeedReadResponsesCarryItemCounts(t *testing.T) {
	h, st := newAnonTestHandler(t, &recordingPuller{})
	router := h.SetupRouter()

	group, err := st.CreateGroup("G")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed.xml", "", "", nil)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	for i := 1; i <= 3; i++ {
		item, err := createTestItem(t, st, feed.ID, fmt.Sprintf("guid-%d", i), fmt.Sprintf("Item %d", i),
			fmt.Sprintf("https://example.com/item%d", i), "Content", 0)
		if err != nil {
			t.Fatalf("create item %d: %v", i, err)
		}
		if i == 1 {
			if err := st.BatchUpdateItemsUnread([]int64{item.ID}, false); err != nil {
				t.Fatalf("mark item read: %v", err)
			}
		}
	}

	feedPath := "/api/feeds/" + strconv.FormatInt(feed.ID, 10)
	readFeed := func(method string, body io.Reader) model.Feed {
		t.Helper()
		w := performRequest(router, method, feedPath, body, map[string]string{"Content-Type": "application/json"})
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: expected 200, got %d: %s", method, feedPath, w.Code, w.Body.String())
		}
		var resp struct {
			Data model.Feed `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode %s response: %v", method, err)
		}
		return resp.Data
	}

	for _, tc := range []struct {
		method string
		body   io.Reader
	}{
		{http.MethodGet, nil},
		{http.MethodPatch, mustJSONBody(t, gin.H{"name": "Renamed"})},
	} {
		got := readFeed(tc.method, tc.body)
		if got.UnreadCount != 2 || got.ItemCount != 3 {
			t.Errorf("%s counts = unread %d, items %d; want unread 2, items 3",
				tc.method, got.UnreadCount, got.ItemCount)
		}
	}
}

func TestNormalizeDiscoveredFeedsNormalizesTitles(t *testing.T) {
	found := []feedfinder.Feed{
		{Title: "  Blog =&gt; Notes  ", Link: "http://example.com/a.xml"},
		{Title: "AT&T Feed", Link: "http://example.com/b.xml"},
		{Title: "std::vector&lt;int&gt;", Link: "http://example.com/c.xml"},
	}

	got := normalizeDiscoveredFeeds(found)

	want := []string{
		"Blog => Notes",
		"AT&T Feed",
		"std::vector<int>",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d feeds, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Title != w {
			t.Fatalf("feed %d title = %q, want %q", i, got[i].Title, w)
		}
	}
}
