package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/store"
)

type searchPayload struct {
	Data struct {
		Feeds []store.SearchFeedResult `json:"feeds"`
		Items []store.SearchItemResult `json:"items"`
	} `json:"data"`
}

func decodeSearch(t *testing.T, w *httptest.ResponseRecorder) searchPayload {
	t.Helper()

	var payload searchPayload
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal search response: %v (body: %s)", err, w.Body.String())
	}
	return payload
}

func searchURL(q string, extra ...string) string {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	for i := 0; i+1 < len(extra); i += 2 {
		v.Set(extra[i], extra[i+1])
	}
	return "/api/search?" + v.Encode()
}

func TestSearchRejectsBlankQuery(t *testing.T) {
	h, _ := newTestHandler(t, &config.Config{}, noopPuller{})
	router := h.SetupRouter()

	for name, target := range map[string]string{
		"missing q":       "/api/search",
		"empty q":         "/api/search?q=",
		"whitespace only": "/api/search?q=%20%20%20",
	} {
		t.Run(name, func(t *testing.T) {
			if w := performRequest(router, http.MethodGet, target, nil, nil); w.Code != http.StatusBadRequest {
				t.Fatalf("GET %s = %d, want 400: %s", target, w.Code, w.Body.String())
			}
		})
	}
}

func TestSearchReturnsMatchingFeedsAndItems(t *testing.T) {
	h, st := newTestHandler(t, &config.Config{}, noopPuller{})
	router := h.SetupRouter()

	golang, err := st.CreateFeed(1, "Golang Weekly", "https://golang.example/feed.xml", "https://golang.example", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	other, err := st.CreateFeed(1, "Cooking Blog", "https://cook.example/feed.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	hit, err := createTestItem(t, st, other.ID, "g1", "Why golang generics matter", "https://cook.example/1", "body", 200)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	if _, err := createTestItem(t, st, other.ID, "g2", "Sourdough starter", "https://cook.example/2", "flour and water", 100); err != nil {
		t.Fatalf("create item: %v", err)
	}

	t.Run("matches feed names and item titles", func(t *testing.T) {
		w := performRequest(router, http.MethodGet, searchURL("golang"), nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
		}

		got := decodeSearch(t, w)
		if len(got.Data.Feeds) != 1 || got.Data.Feeds[0].ID != golang.ID || got.Data.Feeds[0].Name != "Golang Weekly" {
			t.Fatalf("feeds = %+v, want only Golang Weekly", got.Data.Feeds)
		}
		if got.Data.Feeds[0].SiteURL != "https://golang.example" {
			t.Fatalf("feed site_url = %q, want it returned", got.Data.Feeds[0].SiteURL)
		}
		if len(got.Data.Items) != 1 || got.Data.Items[0].ID != hit.ID || got.Data.Items[0].FeedID != other.ID {
			t.Fatalf("items = %+v, want only the golang generics item", got.Data.Items)
		}
	})

	t.Run("feed match is case insensitive and does not need the full word", func(t *testing.T) {
		got := decodeSearch(t, performRequest(router, http.MethodGet, searchURL("COOK"), nil, nil))
		if len(got.Data.Feeds) != 1 || got.Data.Feeds[0].ID != other.ID {
			t.Fatalf("feeds = %+v, want Cooking Blog", got.Data.Feeds)
		}
	})

	t.Run("no match returns empty arrays rather than null", func(t *testing.T) {
		w := performRequest(router, http.MethodGet, searchURL("zzzznomatch"), nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		var raw struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		for _, key := range []string{"feeds", "items"} {
			if string(raw.Data[key]) != "[]" {
				t.Fatalf("%s = %s, want []", key, raw.Data[key])
			}
		}
	})

	t.Run("malformed full-text syntax does not fail the request", func(t *testing.T) {
		for _, q := range []string{`"unbalanced`, `golang AND`, `*`, `a"b`} {
			if w := performRequest(router, http.MethodGet, searchURL(q), nil, nil); w.Code != http.StatusOK {
				t.Fatalf("q=%q status = %d, want 200: %s", q, w.Code, w.Body.String())
			}
		}
	})
}

func TestSearchItemLimit(t *testing.T) {
	h, st := newTestHandler(t, &config.Config{}, noopPuller{})
	router := h.SetupRouter()

	feed, err := st.CreateFeed(1, "Feed", "https://example.com/feed.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}
	inputs := make([]store.BatchCreateItemInput, 0, maxListLimit+20)
	for i := range maxListLimit + 20 {
		inputs = append(inputs, store.BatchCreateItemInput{
			GUID:    fmt.Sprintf("guid-%d", i),
			Title:   fmt.Sprintf("needle article %d", i),
			Link:    fmt.Sprintf("https://example.com/%d", i),
			PubDate: int64(1000 + i),
		})
	}
	if _, err := st.BatchCreateItemsIgnore(feed.ID, inputs); err != nil {
		t.Fatalf("create items: %v", err)
	}

	tests := []struct {
		name      string
		limit     string // empty means the parameter is omitted
		wantCount int    // ignored unless wantStatus is 200
		wantCode  int
	}{
		{name: "default is 10", wantCount: 10, wantCode: http.StatusOK},
		{name: "custom", limit: "3", wantCount: 3, wantCode: http.StatusOK},
		{name: "at the cap", limit: "100", wantCount: 100, wantCode: http.StatusOK},
		{name: "above the cap is clamped", limit: "1000", wantCount: 100, wantCode: http.StatusOK},
		{name: "zero", limit: "0", wantCode: http.StatusBadRequest},
		{name: "negative", limit: "-5", wantCode: http.StatusBadRequest},
		{name: "not a number", limit: "abc", wantCode: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := searchURL("needle")
			if tt.limit != "" {
				target = searchURL("needle", "limit", tt.limit)
			}

			w := performRequest(router, http.MethodGet, target, nil, nil)
			if w.Code != tt.wantCode {
				t.Fatalf("GET %s = %d, want %d: %s", target, w.Code, tt.wantCode, w.Body.String())
			}
			if tt.wantCode != http.StatusOK {
				return
			}

			items := decodeSearch(t, w).Data.Items
			if len(items) != tt.wantCount {
				t.Fatalf("items = %d, want %d", len(items), tt.wantCount)
			}
			// Newest first, so the limit trims the oldest articles.
			if items[0].PubDate < items[len(items)-1].PubDate {
				t.Fatalf("items are not ordered newest first: %d before %d", items[0].PubDate, items[len(items)-1].PubDate)
			}
		})
	}
}

func TestSearchRequiresSession(t *testing.T) {
	h, _ := newTestHandler(t, &config.Config{Password: testPassword}, noopPuller{})
	router := h.SetupRouter()

	if w := performRequest(router, http.MethodGet, searchURL("x"), nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/search without a session = %d, want 401", w.Code)
	}
}
