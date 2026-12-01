package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/model"
)

// greaderLogin performs a ClientLogin and returns the Auth token.
func greaderLogin(t *testing.T, router http.Handler, password string) string {
	t.Helper()

	body := "Email=user&Passwd=" + password
	w := performRequest(
		router,
		http.MethodPost,
		"/accounts/ClientLogin",
		strings.NewReader(body),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("ClientLogin failed: status %d, body %q", w.Code, w.Body.String())
	}

	for _, line := range strings.Split(w.Body.String(), "\n") {
		if strings.HasPrefix(line, "Auth=") {
			return strings.TrimPrefix(line, "Auth=")
		}
	}
	t.Fatalf("ClientLogin response has no Auth token: %q", w.Body.String())
	return ""
}

func greaderAuthHeader(token string) map[string]string {
	return map[string]string{"Authorization": "GoogleLogin auth=" + token}
}

func greaderGet(t *testing.T, router http.Handler, target string, headers map[string]string) (int, map[string]any, string) {
	t.Helper()
	w := performRequest(router, http.MethodGet, target, nil, headers)
	payload := map[string]any{}
	if len(w.Body.Bytes()) > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal greader response %s: %v (body: %s)", target, err, w.Body.String())
		}
	}
	return w.Code, payload, w.Body.String()
}

func greaderPost(t *testing.T, router http.Handler, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	merged := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for key, value := range headers {
		merged[key] = value
	}
	return performRequest(
		router,
		http.MethodPost,
		target,
		strings.NewReader(body),
		merged,
	)
}

// greaderSeededHandler returns a handler seeded with one group, two feeds and
// three items; item2 is read and starred, the others are unread.
type greaderSeed struct {
	group *model.Group
	feed1 int64
	feed2 int64
	item1 int64
	item2 int64
	item3 int64
}

func seedGreaderData(t *testing.T, h *Handler) greaderSeed {
	t.Helper()

	group, err := h.store.CreateGroup("News")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feed1, err := h.store.CreateFeed(group.ID, "Feed 1", "https://example.com/feed1", "https://example.com/site1", "", nil)
	if err != nil {
		t.Fatalf("create feed1: %v", err)
	}
	feed2, err := h.store.CreateFeed(group.ID, "Feed 2", "https://example.com/feed2", "https://example.com/site2", "", nil)
	if err != nil {
		t.Fatalf("create feed2: %v", err)
	}

	mustItem := func(feedID int64, guid, title, link string, pubDate int64) int64 {
		item, err := h.store.CreateItem(feedID, guid, title, link, "content-"+guid, pubDate)
		if err != nil {
			t.Fatalf("create item %s: %v", guid, err)
		}
		return item.ID
	}

	item1 := mustItem(feed1.ID, "g1", "Item 1", "https://example.com/1", 100)
	item2 := mustItem(feed1.ID, "g2", "Item 2", "https://example.com/2", 200)
	item3 := mustItem(feed2.ID, "g3", "Item 3", "https://example.com/3", 300)

	if err := h.store.UpdateItemUnread(item2, false); err != nil {
		t.Fatalf("mark item2 read: %v", err)
	}
	item2Model, err := h.store.GetItem(item2)
	if err != nil {
		t.Fatalf("get item2: %v", err)
	}
	if _, err := h.store.CreateBookmark(&item2Model.ID, &item2Model.FeedID, item2Model.Link, item2Model.Title, item2Model.Content, item2Model.PubDate, "Feed 1"); err != nil {
		t.Fatalf("star item2: %v", err)
	}

	return greaderSeed{
		group: group,
		feed1: feed1.ID,
		feed2: feed2.ID,
		item1: item1,
		item2: item2,
		item3: item3,
	}
}

func TestGreaderPasswordModeAuth(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
	router := h.SetupRouter()

	t.Run("login with web password", func(t *testing.T) {
		token := greaderLogin(t, router, "secret")
		code, payload, _ := greaderGet(t, router, "/reader/api/0/user-info", greaderAuthHeader(token))
		if code != http.StatusOK {
			t.Fatalf("user-info with valid token: %d", code)
		}
		if payload["userName"] != "fusion" {
			t.Errorf("expected userName fusion, got %v", payload["userName"])
		}
	})

	t.Run("wrong password rejected", func(t *testing.T) {
		w := greaderPost(t, router, "/accounts/ClientLogin", "Email=user&Passwd=wrong",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "Error=BadAuthentication") {
			t.Errorf("expected BadAuthentication body, got %q", w.Body.String())
		}
	})

	t.Run("reader endpoints require token", func(t *testing.T) {
		code, _, _ := greaderGet(t, router, "/reader/api/0/user-info", nil)
		if code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without token, got %d", code)
		}
	})

	t.Run("bad token rejected", func(t *testing.T) {
		code, _, _ := greaderGet(t, router, "/reader/api/0/user-info", greaderAuthHeader("deadbeef"))
		if code != http.StatusUnauthorized {
			t.Fatalf("expected 401 with bad token, got %d", code)
		}
	})

	t.Run("token endpoint", func(t *testing.T) {
		token := greaderLogin(t, router, "secret")
		w := performRequest(router, http.MethodGet, "/reader/api/0/token", nil, greaderAuthHeader(token))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if !strings.HasPrefix(w.Body.String(), "T=") {
			t.Errorf("expected T= prefix, got %q", w.Body.String())
		}
	})
}

func TestGreaderDedicatedPassword(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{
		Password:        "web-secret",
		GreaderPassword: "greader-secret",
	})
	router := h.SetupRouter()

	t.Run("greader password works", func(t *testing.T) {
		token := greaderLogin(t, router, "greader-secret")
		code, _, _ := greaderGet(t, router, "/reader/api/0/user-info", greaderAuthHeader(token))
		if code != http.StatusOK {
			t.Fatalf("user-info with dedicated token: %d", code)
		}
	})

	t.Run("web password cannot log in", func(t *testing.T) {
		w := greaderPost(t, router, "/accounts/ClientLogin", "Email=user&Passwd=web-secret",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("FUSION_PASSWORD must not authenticate the greader API, got %d", w.Code)
		}
	})
}

func TestGreaderRateLimit(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{
		Password:       "secret",
		LoginRateLimit: 2,
		LoginWindow:    60,
		LoginBlock:     300,
	})
	router := h.SetupRouter()

	for i := 0; i < 2; i++ {
		w := greaderPost(t, router, "/accounts/ClientLogin", "Email=user&Passwd=wrong",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, w.Code)
		}
	}

	w := greaderPost(t, router, "/accounts/ClientLogin", "Email=user&Passwd=secret",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated failures, got %d", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429")
	}
}

func TestGreaderOIDCOnlyModes(t *testing.T) {
	discovery := newOIDCTestServer(t)

	t.Run("without dedicated password the API is closed", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{
			OIDCIssuer:       discovery.URL,
			OIDCClientID:     "fusion",
			OIDCClientSecret: "x",
		})
		router := h.SetupRouter()

		w := greaderPost(t, router, "/accounts/ClientLogin", "Email=user&Passwd=anything",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("ClientLogin must fail in OIDC-only mode, got %d", w.Code)
		}

		code, _, _ := greaderGet(t, router, "/reader/api/0/user-info", nil)
		if code != http.StatusUnauthorized {
			t.Fatalf("reader endpoint must be closed in OIDC-only mode, got %d", code)
		}
	})

	t.Run("dedicated password reopens it", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{
			OIDCIssuer:       discovery.URL,
			OIDCClientID:     "fusion",
			OIDCClientSecret: "x",
			GreaderPassword:  "greader-secret",
		})
		router := h.SetupRouter()

		token := greaderLogin(t, router, "greader-secret")
		code, _, _ := greaderGet(t, router, "/reader/api/0/subscription/list", greaderAuthHeader(token))
		if code != http.StatusOK {
			t.Fatalf("reader endpoint with dedicated password: %d", code)
		}
	})
}

func TestGreaderAnonymousMode(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{})
	router := h.SetupRouter()

	t.Run("any password logs in", func(t *testing.T) {
		greaderLogin(t, router, "whatever")
	})

	t.Run("reader endpoints open without token", func(t *testing.T) {
		code, _, _ := greaderGet(t, router, "/reader/api/0/user-info", nil)
		if code != http.StatusOK {
			t.Fatalf("expected 200 in anonymous mode, got %d", code)
		}
	})
}

func TestGreaderTokenStability(t *testing.T) {
	cfg := &config.Config{Password: "secret"}

	h1 := newAuthModeTestHandler(t, cfg)
	token := greaderLogin(t, h1.SetupRouter(), "secret")

	// A new handler on the same config accepts the old token: no server-side
	// state means a restart never logs clients out.
	h2 := newAuthModeTestHandler(t, cfg)
	code, _, _ := greaderGet(t, h2.SetupRouter(), "/reader/api/0/user-info", greaderAuthHeader(token))
	if code != http.StatusOK {
		t.Fatalf("token must survive a restart, got %d", code)
	}

	// Changing the password must invalidate old tokens.
	h3 := newAuthModeTestHandler(t, &config.Config{Password: "changed"})
	code, _, _ = greaderGet(t, h3.SetupRouter(), "/reader/api/0/user-info", greaderAuthHeader(token))
	if code != http.StatusUnauthorized {
		t.Fatalf("old token must stop working after a password change, got %d", code)
	}
}

func TestGreaderListsAndCounts(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
	seed := seedGreaderData(t, h)
	router := h.SetupRouter()
	headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

	t.Run("tag list", func(t *testing.T) {
		code, payload, _ := greaderGet(t, router, "/reader/api/0/tag/list?output=json", headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		tags, ok := payload["tags"].([]any)
		if !ok {
			t.Fatalf("expected tags array, got %v", payload["tags"])
		}
		found := false
		for _, tag := range tags {
			if tag.(map[string]any)["id"] == "user/-/label/News" {
				found = true
			}
		}
		if !found {
			t.Errorf("expected label tag user/-/label/News in %v", tags)
		}
	})

	t.Run("subscription list", func(t *testing.T) {
		code, payload, _ := greaderGet(t, router, "/reader/api/0/subscription/list", headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		subs, ok := payload["subscriptions"].([]any)
		if !ok || len(subs) != 2 {
			t.Fatalf("expected 2 subscriptions, got %v", payload["subscriptions"])
		}
		first := subs[0].(map[string]any)
		if first["id"] != "feed/"+strconv.FormatInt(seed.feed1, 10) {
			t.Errorf("unexpected first subscription: %v", first)
		}
		cat := first["categories"].([]any)[0].(map[string]any)
		if cat["id"] != "user/-/label/News" || cat["label"] != "News" {
			t.Errorf("unexpected category: %v", cat)
		}
		if first["url"] != "https://example.com/feed1" {
			t.Errorf("unexpected feed url: %v", first["url"])
		}
		if first["htmlUrl"] != "https://example.com/site1" {
			t.Errorf("unexpected html url: %v", first["htmlUrl"])
		}
	})

	t.Run("unread count", func(t *testing.T) {
		code, payload, _ := greaderGet(t, router, "/reader/api/0/unread-count", headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		entries, ok := payload["unreadcounts"].([]any)
		if !ok {
			t.Fatalf("expected unreadcounts array, got %v", payload["unreadcounts"])
		}
		var total float64
		foundLabel := false
		for _, entry := range entries {
			e := entry.(map[string]any)
			switch e["id"] {
			case "user/-/state/com.google/reading-list":
				total = e["count"].(float64)
			case "user/-/label/News":
				foundLabel = true
				if e["count"].(float64) != 2 {
					t.Errorf("label count: expected 2 unread, got %v", e["count"])
				}
			}
		}
		if total != 2 {
			t.Errorf("reading-list count: expected 2 unread, got %v", total)
		}
		if !foundLabel {
			t.Errorf("expected label entry in unreadcounts: %v", entries)
		}
	})

	t.Run("unread count via POST body", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/unread-count", "", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("POST on read endpoint failed: %d", w.Code)
		}
	})
}

func TestGreaderStreamItemsIDs(t *testing.T) {
	// Each subtest gets its own handler and seed so they stay independent.
	newSeeded := func(t *testing.T) (*Handler, greaderSeed, http.Handler, map[string]string) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		return h, seed, router, greaderAuthHeader(greaderLogin(t, router, "secret"))
	}

	t.Run("reading list newest first with unread exclusion", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		code, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/items/ids?s=user/-/state/com.google/reading-list&xt=user/-/state/com.google/read&n=50",
			headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		refs, ok := payload["itemRefs"].([]any)
		if !ok {
			t.Fatalf("expected itemRefs, got %v", payload["itemRefs"])
		}
		if len(refs) != 2 {
			t.Fatalf("expected 2 unread refs, got %d", len(refs))
		}
		if refs[0].(map[string]any)["id"] != strconv.FormatInt(seed.item3, 10) {
			t.Errorf("expected newest first (item3), got %v", refs[0])
		}
		if _, has := payload["continuation"]; has {
			t.Errorf("no continuation expected when fewer than n results")
		}
	})

	t.Run("pagination walks all items", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		seen := []string{}
		continuation := ""
		for {
			target := "/reader/api/0/stream/items/ids?s=user/-/state/com.google/reading-list&n=1"
			if continuation != "" {
				target += "&c=" + continuation
			}
			code, payload, _ := greaderGet(t, router, target, headers)
			if code != http.StatusOK {
				t.Fatalf("expected 200, got %d", code)
			}
			refs := payload["itemRefs"].([]any)
			if len(refs) == 0 {
				// The final continuation points past the oldest item; the
				// follow-up page is legitimately empty and ends the walk.
				if _, has := payload["continuation"]; has {
					t.Fatalf("empty page must not carry a continuation")
				}
				break
			}
			if len(refs) != 1 {
				t.Fatalf("expected 1 ref per page, got %d", len(refs))
			}
			seen = append(seen, refs[0].(map[string]any)["id"].(string))
			next, has := payload["continuation"].(string)
			if !has || next == "" {
				break
			}
			continuation = next
		}
		if len(seen) != 3 {
			t.Fatalf("expected 3 pages, walked %v", seen)
		}
		if seen[0] != strconv.FormatInt(seed.item3, 10) || seen[2] != strconv.FormatInt(seed.item1, 10) {
			t.Errorf("expected newest-first walk [item3,item2,item1], got %v", seen)
		}
	})

	t.Run("feed and label streams", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		_, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/items/ids?s=feed/"+strconv.FormatInt(seed.feed1, 10)+"&n=50", headers)
		if refs := payload["itemRefs"].([]any); len(refs) != 2 {
			t.Errorf("expected 2 refs in feed1 stream, got %d", len(refs))
		}

		_, payload, _ = greaderGet(t, router, "/reader/api/0/stream/items/ids?s=user/-/label/News&n=50", headers)
		if refs := payload["itemRefs"].([]any); len(refs) != 3 {
			t.Errorf("expected 3 refs in label stream, got %d", len(refs))
		}

		_, payload, _ = greaderGet(t, router, "/reader/api/0/stream/items/ids?s=user/-/label/NoSuchFolder&n=50", headers)
		if refs := payload["itemRefs"].([]any); len(refs) != 0 {
			t.Errorf("unknown label must be an empty stream, got %v", refs)
		}
	})

	t.Run("starred stream", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		_, payload, _ := greaderGet(t, router, "/reader/api/0/stream/items/ids?s=user/-/state/com.google/starred&n=50", headers)
		refs := payload["itemRefs"].([]any)
		if len(refs) != 1 || refs[0].(map[string]any)["id"] != strconv.FormatInt(seed.item2, 10) {
			t.Errorf("expected only starred item2, got %v", refs)
		}
	})

	t.Run("oldest order", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		_, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/items/ids?s=user/-/state/com.google/reading-list&r=o&n=50", headers)
		refs := payload["itemRefs"].([]any)
		if len(refs) != 3 || refs[0].(map[string]any)["id"] != strconv.FormatInt(seed.item1, 10) {
			t.Errorf("expected oldest-first starting at item1, got %v", refs)
		}
	})

	t.Run("ot keys on arrival time not pub_date", func(t *testing.T) {
		_, _, router, headers := newSeeded(t)
		// All seeded items have ancient pub_dates (100..300) but were just
		// inserted; an incremental sync with ot=now-10s must return them.
		ot := time.Now().Unix() - 10
		_, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/items/ids?s=user/-/state/com.google/reading-list&ot="+strconv.FormatInt(ot, 10)+"&n=50", headers)
		if refs := payload["itemRefs"].([]any); len(refs) != 3 {
			t.Errorf("newly fetched items with old pub_date must not be missed, got %d refs", len(refs))
		}

		// A usec-form ot (as copied from timestampUsec) must work too.
		usec := (time.Now().Unix() - 10) * 1_000_000
		_, payload, _ = greaderGet(t, router,
			"/reader/api/0/stream/items/ids?s=user/-/state/com.google/reading-list&ot="+strconv.FormatInt(usec, 10)+"&n=50", headers)
		if refs := payload["itemRefs"].([]any); len(refs) != 3 {
			t.Errorf("usec-form ot must work, got %d refs", len(refs))
		}

		// And a far-future ot returns nothing.
		_, payload, _ = greaderGet(t, router,
			"/reader/api/0/stream/items/ids?s=user/-/state/com.google/reading-list&ot=9999999999&n=50", headers)
		if refs := payload["itemRefs"].([]any); len(refs) != 0 {
			t.Errorf("future ot must return nothing, got %v", refs)
		}
	})

	t.Run("bad params", func(t *testing.T) {
		_, _, router, headers := newSeeded(t)
		for _, target := range []string{
			"/reader/api/0/stream/items/ids?s=feed/abc&n=50",
			"/reader/api/0/stream/items/ids?s=feed/1&c=abc",
			"/reader/api/0/stream/items/ids?s=feed/1&n=abc",
			"/reader/api/0/stream/items/ids?s=feed/1&ot=abc",
		} {
			w := greaderPost(t, router, target, "", headers)
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s must be 400, got %d", target, w.Code)
			}
		}
	})
}

func TestGreaderStreamItemsContents(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
	seed := seedGreaderData(t, h)
	router := h.SetupRouter()
	headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

	t.Run("decimal ids", func(t *testing.T) {
		code, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/items/contents?i="+strconv.FormatInt(seed.item1, 10)+"&i="+strconv.FormatInt(seed.item2, 10),
			headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		items, ok := payload["items"].([]any)
		if !ok || len(items) != 2 {
			t.Fatalf("expected 2 items, got %v", payload["items"])
		}

		byTitle := map[string]map[string]any{}
		for _, item := range items {
			entry := item.(map[string]any)
			byTitle[entry["title"].(string)] = entry
		}

		item1 := byTitle["Item 1"]
		if item1["id"] != fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item1) {
			t.Errorf("unexpected long-form id: %v", item1["id"])
		}
		if item1["published"].(float64) != 100 {
			t.Errorf("expected published=pub_date 100, got %v", item1["published"])
		}
		categories := item1["categories"].([]any)
		if len(categories) != 1 || categories[0] != "user/-/label/News" {
			t.Errorf("unread item categories should carry only the label, got %v", categories)
		}

		item2 := byTitle["Item 2"]
		var hasRead, hasStarred bool
		for _, cat := range item2["categories"].([]any) {
			switch cat {
			case "user/-/state/com.google/read":
				hasRead = true
			case "user/-/state/com.google/starred":
				hasStarred = true
			}
		}
		if !hasRead || !hasStarred {
			t.Errorf("read+starred item must carry both states, got %v", item2["categories"])
		}
		origin := item2["origin"].(map[string]any)
		if origin["title"] != "Feed 1" {
			t.Errorf("unexpected origin title: %v", origin)
		}
	})

	t.Run("long-form id", func(t *testing.T) {
		longForm := fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item2)
		_, payload, _ := greaderGet(t, router, "/reader/api/0/stream/items/contents?i="+longForm, headers)
		items := payload["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["title"] != "Item 2" {
			t.Fatalf("long-form id must resolve to item2, got %v", items)
		}
	})

	t.Run("long-form id where hex and decimal text differ", func(t *testing.T) {
		// Fill items up to id 16 (0x10): its zero-padded hex form
		// "0000000000000010" would be misread as decimal 10 by a
		// decimal-first parser.
		for i := 4; i <= 16; i++ {
			if _, err := h.store.CreateItem(seed.feed1, fmt.Sprintf("g%d", i), fmt.Sprintf("Filler %d", i), fmt.Sprintf("https://example.com/f/%d", i), "c", 100); err != nil {
				t.Fatalf("create filler item: %v", err)
			}
		}
		longForm := fmt.Sprintf("tag:google.com,2005:reader/item/%016x", int64(16))
		_, payload, _ := greaderGet(t, router, "/reader/api/0/stream/items/contents?i="+longForm, headers)
		items := payload["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("expected 1 item for long-form 16, got %v", items)
		}
		if got := items[0].(map[string]any)["id"].(string); got != longForm {
			t.Fatalf("long-form id 0x10 must resolve to item 16, resolved %s", got)
		}
	})

	t.Run("missing i", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/stream/items/contents", "", headers)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 without i, got %d", w.Code)
		}
	})
}

func TestGreaderStreamContentsByPath(t *testing.T) {
	newSeeded := func(t *testing.T) (*Handler, greaderSeed, http.Handler, map[string]string) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		return h, seed, router, greaderAuthHeader(greaderLogin(t, router, "secret"))
	}

	t.Run("reading-list pagination walks all items without dup or miss", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		seen := map[string]bool{}
		continuation := ""
		pages := 0
		for {
			target := "/reader/api/0/stream/contents/user/-/state/com.google/reading-list?n=1"
			if continuation != "" {
				target += "&c=" + continuation
			}
			code, payload, _ := greaderGet(t, router, target, headers)
			if code != http.StatusOK {
				t.Fatalf("expected 200, got %d", code)
			}
			items := payload["items"].([]any)
			for _, item := range items {
				id := item.(map[string]any)["id"].(string)
				if seen[id] {
					t.Fatalf("item %s delivered twice", id)
				}
				seen[id] = true
			}
			pages++
			next, has := payload["continuation"].(string)
			if !has || next == "" || len(items) == 0 {
				break
			}
			continuation = next
		}
		if len(seen) != 3 {
			t.Fatalf("expected all 3 items across pages, saw %v", seen)
		}
		for _, id := range []string{
			fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item1),
			fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item2),
			fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item3),
		} {
			if !seen[id] {
				t.Fatalf("item %s missing from the walk", id)
			}
		}
		if pages < 3 {
			t.Fatalf("expected at least 3 pages, got %d", pages)
		}
	})

	t.Run("feed stream filters and renders entries", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		code, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/contents/feed/"+strconv.FormatInt(seed.feed1, 10)+"?n=50", headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		items := payload["items"].([]any)
		if len(items) != 2 {
			t.Fatalf("expected 2 items in feed1 stream, got %d", len(items))
		}
		entry := items[0].(map[string]any)
		if entry["origin"].(map[string]any)["title"] != "Feed 1" {
			t.Errorf("unexpected origin: %v", entry["origin"])
		}
		if payload["id"] != "feed/"+strconv.FormatInt(seed.feed1, 10) {
			t.Errorf("expected the echoed stream id, got %v", payload["id"])
		}
	})

	t.Run("label stream and xt=read exclusion", func(t *testing.T) {
		_, _, router, headers := newSeeded(t)
		_, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/label/News?n=50", headers)
		if items := payload["items"].([]any); len(items) != 3 {
			t.Errorf("expected 3 items in label stream, got %d", len(items))
		}

		_, payload, _ = greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/state/com.google/reading-list?xt=user/-/state/com.google/read&n=50", headers)
		if items := payload["items"].([]any); len(items) != 2 {
			t.Errorf("xt=read must exclude the read item, got %d items", len(items))
		}
	})

	t.Run("unknown stream is an empty payload", func(t *testing.T) {
		_, _, router, headers := newSeeded(t)
		code, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/label/None", headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		if items := payload["items"].([]any); len(items) != 0 {
			t.Errorf("unknown stream must return no items, got %v", items)
		}
	})

	t.Run("r=o orders entries oldest-first within each page", func(t *testing.T) {
		_, seed, router, headers := newSeeded(t)
		code, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/state/com.google/reading-list?r=o&n=2", headers)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d", code)
		}
		items := payload["items"].([]any)
		if len(items) != 2 {
			t.Fatalf("expected 2 items, got %d", len(items))
		}
		if got := items[0].(map[string]any)["id"].(string); got != fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item1) {
			t.Errorf("r=o must list the oldest item first, got %s", got)
		}
		if got := items[1].(map[string]any)["id"].(string); got != fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item2) {
			t.Errorf("second item under r=o must be item2, got %s", got)
		}

		// Default order stays newest-first.
		_, payload, _ = greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/state/com.google/reading-list?n=2", headers)
		items = payload["items"].([]any)
		if got := items[0].(map[string]any)["id"].(string); got != fmt.Sprintf("tag:google.com,2005:reader/item/%016x", seed.item3) {
			t.Errorf("default order must list the newest item first, got %s", got)
		}
	})

	t.Run("ot filter applies", func(t *testing.T) {
		_, _, router, headers := newSeeded(t)
		// Seeded items arrived just now: ot far in the future returns none,
		// ot now-10s returns all, keyed on arrival time.
		_, payload, _ := greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/state/com.google/reading-list?ot=9999999999&n=50", headers)
		if items := payload["items"].([]any); len(items) != 0 {
			t.Errorf("future ot must return no items, got %d", len(items))
		}
		_, payload, _ = greaderGet(t, router,
			"/reader/api/0/stream/contents/user/-/state/com.google/reading-list?ot="+
				strconv.FormatInt(time.Now().Unix()-10, 10)+"&n=50", headers)
		if items := payload["items"].([]any); len(items) != 3 {
			t.Errorf("recent ot must return all items, got %d", len(items))
		}
	})
}

func TestGreaderEditTag(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
	seed := seedGreaderData(t, h)
	router := h.SetupRouter()
	headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

	t.Run("mark read", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/edit-tag",
			"i="+strconv.FormatInt(seed.item1, 10)+"&a=user/-/state/com.google/read", headers)
		if w.Code != http.StatusOK || w.Body.String() != "OK" {
			t.Fatalf("expected OK, got %d %q", w.Code, w.Body.String())
		}
		item, err := h.store.GetItem(seed.item1)
		if err != nil {
			t.Fatalf("get item1: %v", err)
		}
		if item.Unread {
			t.Errorf("item1 should be read after edit-tag")
		}
	})

	t.Run("mark unread again", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/edit-tag",
			"i="+strconv.FormatInt(seed.item1, 10)+"&r=user/-/state/com.google/read", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		item, _ := h.store.GetItem(seed.item1)
		if !item.Unread {
			t.Errorf("item1 should be unread after removing the read state")
		}
	})

	t.Run("star and unstar", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/edit-tag",
			"i="+strconv.FormatInt(seed.item1, 10)+"&a=user/-/state/com.google/starred", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		item, _ := h.store.GetItem(seed.item1)
		if exists, err := h.store.BookmarkExists(item.Link); err != nil || !exists {
			t.Errorf("item1 should be bookmarked after adding starred")
		}

		w = greaderPost(t, router, "/reader/api/0/edit-tag",
			"i="+strconv.FormatInt(seed.item1, 10)+"&r=user/-/state/com.google/starred", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		if exists, err := h.store.BookmarkExists(item.Link); err != nil || exists {
			t.Errorf("bookmark should be gone after removing starred")
		}
	})

	t.Run("unknown state is a no-op", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/edit-tag",
			"i="+strconv.FormatInt(seed.item1, 10)+"&a=user/-/state/com.google/like", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("unknown add state must not error, got %d", w.Code)
		}
	})

	t.Run("missing i", func(t *testing.T) {
		w := greaderPost(t, router, "/reader/api/0/edit-tag", "a=user/-/state/com.google/read", headers)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 without i, got %d", w.Code)
		}
	})
}

func TestGreaderMarkAllRead(t *testing.T) {
	t.Run("whole reading list", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		w := greaderPost(t, router, "/reader/api/0/mark-all-read",
			"s=user/-/state/com.google/reading-list", headers)
		if w.Code != http.StatusOK || w.Body.String() != "OK" {
			t.Fatalf("expected OK, got %d %q", w.Code, w.Body.String())
		}
		for _, id := range []int64{seed.item1, seed.item2, seed.item3} {
			item, err := h.store.GetItem(id)
			if err != nil {
				t.Fatalf("get item %d: %v", id, err)
			}
			if item.Unread {
				t.Errorf("item %d should be read after mark-all", id)
			}
		}
	})

	t.Run("label with a past usec cutoff marks nothing", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		pastUsec := strconv.FormatInt(int64(1000)*1_000_000, 10)
		w := greaderPost(t, router, "/reader/api/0/mark-all-read",
			"s=user/-/label/News&ts="+pastUsec, headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		for _, id := range []int64{seed.item1, seed.item3} {
			item, _ := h.store.GetItem(id)
			if !item.Unread {
				t.Errorf("item %d is far newer than the cutoff and must stay unread", id)
			}
		}
	})

	t.Run("label with a future usec cutoff marks everything", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		futureUsec := strconv.FormatInt((time.Now().Unix()+3600)*1_000_000, 10)
		w := greaderPost(t, router, "/reader/api/0/mark-all-read",
			"s=user/-/label/News&ts="+futureUsec, headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		for _, id := range []int64{seed.item1, seed.item3} {
			item, _ := h.store.GetItem(id)
			if item.Unread {
				t.Errorf("item %d is older than the future cutoff and should be read", id)
			}
		}
	})

	t.Run("feed stream", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		w := greaderPost(t, router, "/reader/api/0/mark-all-read",
			"s=feed/"+strconv.FormatInt(seed.feed2, 10), headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		item3, _ := h.store.GetItem(seed.item3)
		if item3.Unread {
			t.Errorf("item3 should be read after marking its feed")
		}
		item1, _ := h.store.GetItem(seed.item1)
		if !item1.Unread {
			t.Errorf("item1 belongs to feed1 and must stay unread")
		}
	})

	t.Run("unknown feed is 404, unknown label is a no-op", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		w := greaderPost(t, router, "/reader/api/0/mark-all-read", "s=feed/9999", headers)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", w.Code)
		}
		w = greaderPost(t, router, "/reader/api/0/mark-all-read", "s=user/-/label/None", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
	})
}

func TestGreaderSubscriptionManagement(t *testing.T) {
	newHandler := func(t *testing.T) (*Handler, greaderSeed, http.Handler, map[string]string) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		return h, seed, router, greaderAuthHeader(greaderLogin(t, router, "secret"))
	}

	t.Run("quickadd creates a feed in the default group", func(t *testing.T) {
		h, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/quickadd",
			"quickadd=https://example.com/newfeed", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		payload := map[string]any{}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatalf("quickadd response is not JSON: %v (%s)", err, w.Body.String())
		}
		if payload["numResults"].(float64) != 1 {
			t.Fatalf("expected numResults 1, got %v", payload)
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(payload["streamId"].(string), "feed/"), 10, 64)
		if err != nil {
			t.Fatalf("bad streamId %q", payload["streamId"])
		}
		feed, err := h.store.GetFeed(id)
		if err != nil {
			t.Fatalf("created feed not found: %v", err)
		}
		if feed.GroupID != 1 {
			t.Errorf("quickadd must target the default group, got group %d", feed.GroupID)
		}
	})

	t.Run("quickadd is idempotent", func(t *testing.T) {
		_, seed, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/quickadd",
			"quickadd=https://example.com/feed1", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		payload := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &payload)
		if payload["streamId"] != "feed/"+strconv.FormatInt(seed.feed1, 10) {
			t.Errorf("re-adding an existing feed must report it, got %v", payload)
		}
	})

	t.Run("quickadd SSRF guard", func(t *testing.T) {
		_, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/quickadd",
			"quickadd=http://localhost/feed.xml", headers)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("private URL must be rejected, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("subscribe creates feed and label", func(t *testing.T) {
		h, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=subscribe&s=https://example.com/other&a=user/-/label/Tech&t=Other Feed", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		feeds, err := h.store.ListFeeds()
		if err != nil {
			t.Fatalf("list feeds: %v", err)
		}
		groups, err := h.store.ListGroups()
		if err != nil {
			t.Fatalf("list groups: %v", err)
		}
		groupIDByName := map[string]int64{}
		for _, group := range groups {
			groupIDByName[group.Name] = group.ID
		}
		techID, ok := groupIDByName["Tech"]
		if !ok {
			t.Fatal("label Tech must have been created")
		}
		var found bool
		for _, feed := range feeds {
			if feed.Link == "https://example.com/other" {
				found = true
				if feed.Name != "Other Feed" {
					t.Errorf("expected title from t=, got %q", feed.Name)
				}
				if feed.GroupID != techID {
					t.Errorf("feed must be in group Tech, got group id %d", feed.GroupID)
				}
			}
		}
		if !found {
			t.Fatal("subscribed feed not found")
		}
	})

	t.Run("subscribe on existing feed moves it (single label)", func(t *testing.T) {
		h, seed, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=subscribe&s=feed/"+strconv.FormatInt(seed.feed1, 10)+"&a=user/-/label/Moved", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		feed, err := h.store.GetFeed(seed.feed1)
		if err != nil {
			t.Fatalf("get feed1: %v", err)
		}
		groups, _ := h.store.ListGroups()
		moved := false
		for _, group := range groups {
			if group.Name == "Moved" && feed.GroupID == group.ID {
				moved = true
			}
		}
		if !moved {
			t.Errorf("feed1 must have moved to the new label, group_id=%d", feed.GroupID)
		}
	})

	t.Run("edit renames", func(t *testing.T) {
		h, seed, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=edit&s=feed/"+strconv.FormatInt(seed.feed1, 10)+"&t=Renamed", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		feed, _ := h.store.GetFeed(seed.feed1)
		if feed.Name != "Renamed" {
			t.Errorf("expected renamed feed, got %q", feed.Name)
		}
	})

	t.Run("unsubscribe deletes", func(t *testing.T) {
		h, seed, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=unsubscribe&s=feed/"+strconv.FormatInt(seed.feed1, 10), headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		if _, err := h.store.GetFeed(seed.feed1); err == nil {
			t.Error("feed1 must be deleted after unsubscribe")
		}
	})

	t.Run("unsubscribe missing feed", func(t *testing.T) {
		_, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=unsubscribe&s=feed/9999", headers)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", w.Code)
		}
	})

	t.Run("invalid ac", func(t *testing.T) {
		_, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=bogus&s=feed/1", headers)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})

	t.Run("subscribe accepts the protocol-standard feed/<url> form", func(t *testing.T) {
		h, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=subscribe&s=feed/https://example.com/prefixed&t=Prefixed Feed", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		feeds, err := h.store.ListFeeds()
		if err != nil {
			t.Fatalf("list feeds: %v", err)
		}
		var found bool
		for _, feed := range feeds {
			if feed.Link == "https://example.com/prefixed" {
				found = true
				if feed.Name != "Prefixed Feed" {
					t.Errorf("expected title from t=, got %q", feed.Name)
				}
			}
		}
		if !found {
			t.Fatal("feed behind feed/ prefix must be created with the stripped URL")
		}
	})

	t.Run("subscribe strips repeated feed/ prefixes", func(t *testing.T) {
		h, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=subscribe&s=feed/feed/https://example.com/twice", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		if _, err := h.greaderResolveFeed("https://example.com/twice"); err != nil {
			t.Fatalf("twice-prefixed URL must resolve after stripping: %v", err)
		}
	})

	t.Run("subscribe on an existing feed via feed/<url> moves it", func(t *testing.T) {
		h, seed, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=subscribe&s=feed/https://example.com/feed1&a=user/-/label/Moved2", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		feed, err := h.store.GetFeed(seed.feed1)
		if err != nil {
			t.Fatalf("get feed1: %v", err)
		}
		groups, _ := h.store.ListGroups()
		moved := false
		for _, group := range groups {
			if group.Name == "Moved2" && feed.GroupID == group.ID {
				moved = true
			}
		}
		if !moved {
			t.Errorf("feed1 must move via the feed/<url> form, group_id=%d", feed.GroupID)
		}
	})

	t.Run("unsubscribe via feed/<url> deletes, missing url is 404 not 500", func(t *testing.T) {
		h, seed, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=unsubscribe&s=feed/https://example.com/feed1", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		if _, err := h.store.GetFeed(seed.feed1); err == nil {
			t.Error("feed1 must be deleted when unsubscribed via its URL form")
		}

		w = greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=unsubscribe&s=feed/https://nope.example.com/x", headers)
		if w.Code != http.StatusNotFound {
			t.Fatalf("missing URL must be 404, got %d", w.Code)
		}

		w = greaderPost(t, router, "/reader/api/0/subscription/edit",
			"ac=edit&s=feed/https://nope.example.com/x&t=Y", headers)
		if w.Code != http.StatusNotFound {
			t.Fatalf("edit on a missing URL must be 404, got %d", w.Code)
		}
	})

	t.Run("quickadd accepts the feed/ prefix", func(t *testing.T) {
		h, _, router, headers := newHandler(t)
		w := greaderPost(t, router, "/reader/api/0/subscription/quickadd",
			"quickadd=feed/https://example.com/quick-prefixed", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		if _, err := h.greaderResolveFeed("https://example.com/quick-prefixed"); err != nil {
			t.Fatalf("quickadd behind feed/ must create with the stripped URL: %v", err)
		}
	})
}

func TestGreaderTagRenameDisable(t *testing.T) {
	t.Run("rename-tag", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		w := greaderPost(t, router, "/reader/api/0/rename-tag",
			"s=user/-/label/News&a=user/-/label/Daily", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d", w.Code)
		}
		group, err := h.store.GetGroup(seed.group.ID)
		if err != nil {
			t.Fatalf("get group: %v", err)
		}
		if group.Name != "Daily" {
			t.Errorf("expected renamed group, got %q", group.Name)
		}
	})

	t.Run("rename-tag missing group", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		w := greaderPost(t, router, "/reader/api/0/rename-tag",
			"s=user/-/label/None&a=user/-/label/New", headers)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", w.Code)
		}
	})

	t.Run("disable-tag moves feeds to default and deletes group", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		seed := seedGreaderData(t, h)
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		w := greaderPost(t, router, "/reader/api/0/disable-tag",
			"s=user/-/label/News", headers)
		if w.Code != http.StatusOK {
			t.Fatalf("expected OK, got %d: %s", w.Code, w.Body.String())
		}
		if _, err := h.store.GetGroup(seed.group.ID); err == nil {
			t.Error("group must be deleted")
		}
		feed, err := h.store.GetFeed(seed.feed1)
		if err != nil {
			t.Fatalf("feed1 must survive: %v", err)
		}
		if feed.GroupID != 1 {
			t.Errorf("feed1 must be moved to the default group, got %d", feed.GroupID)
		}
	})

	t.Run("disable-tag on the default group is rejected", func(t *testing.T) {
		h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
		router := h.SetupRouter()
		headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

		groups, err := h.store.ListGroups()
		if err != nil {
			t.Fatalf("list groups: %v", err)
		}
		var defaultName string
		for _, group := range groups {
			if group.ID == 1 {
				defaultName = group.Name
			}
		}

		w := greaderPost(t, router, "/reader/api/0/disable-tag",
			"s=user/-/label/"+defaultName, headers)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("default group must not be deletable, got %d", w.Code)
		}
	})
}

func TestGreaderNotImplementedFallbacks(t *testing.T) {
	h := newAuthModeTestHandler(t, &config.Config{Password: "secret"})
	router := h.SetupRouter()
	headers := greaderAuthHeader(greaderLogin(t, router, "secret"))

	for _, target := range []string{
		"/reader/api/0/preference/list",
		"/reader/api/0/preference/stream/list",
		"/reader/api/0/friend/list",
		"/reader/api/0/some/unknown/probe",
	} {
		code, _, _ := greaderGet(t, router, target, headers)
		if code != http.StatusOK {
			t.Fatalf("%s must answer 200, got %d", target, code)
		}
	}
}
