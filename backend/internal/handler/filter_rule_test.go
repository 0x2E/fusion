package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
)

type filterRuleEnvelope struct {
	Data model.FilterRule `json:"data"`
}

type filterRuleListEnvelope struct {
	Data  []*model.FilterRule `json:"data"`
	Total int                 `json:"total"`
}

type filterPreviewEnvelope struct {
	Data model.FilterRulePreview `json:"data"`
}

type filterApplyEnvelope struct {
	Data model.FilterRuleApplyResult `json:"data"`
}

func newFilterRuleTestRouter(t *testing.T) (*gin.Engine, *http.Cookie, *store.Store) {
	t.Helper()

	h, st := newFeverTestHandler(t)
	r := h.SetupRouter()
	return r, loginSessionCookie(t, r, "secret"), st
}

func decodeFilterRule(t *testing.T, w *httptest.ResponseRecorder) model.FilterRule {
	t.Helper()

	var envelope filterRuleEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode rule response: %v (body: %s)", err, w.Body.String())
	}
	return envelope.Data
}

func TestFilterRuleValidationErrors(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	feed, err := st.CreateFeed(1, "Feed", "https://example.com/feed", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	tests := []struct {
		name string
		body any
	}{
		{name: "invalid regex", body: map[string]any{"mode": "match", "pattern": "(", "action": "read"}},
		{name: "empty pattern", body: map[string]any{"mode": "match", "pattern": "   ", "action": "read"}},
		{name: "pattern over 512 bytes", body: map[string]any{"mode": "match", "pattern": strings.Repeat("a", 513), "action": "read"}},
		{name: "bad mode", body: map[string]any{"mode": "fuzzy", "pattern": "x", "action": "read"}},
		{name: "bad action", body: map[string]any{"mode": "match", "pattern": "x", "action": "archive"}},
		{name: "both scope ids", body: map[string]any{"feed_id": feed.ID, "group_id": 1, "mode": "match", "pattern": "x", "action": "read"}},
		{name: "unknown feed", body: map[string]any{"feed_id": 999999, "mode": "match", "pattern": "x", "action": "read"}},
		{name: "unknown group", body: map[string]any{"group_id": 999999, "mode": "match", "pattern": "x", "action": "read"}},
		{name: "missing fields", body: map[string]any{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := performRequest(r, http.MethodPost, "/api/rules", mustJSONBody(t, tt.body), nil, cookie)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), `"error"`) {
				t.Fatalf("expected an error body, got %s", w.Body.String())
			}
		})
	}

	// Preview validates the same way, and a preview for a missing rule id is
	// irrelevant because the body is unsaved.
	w := performRequest(r, http.MethodPost, "/api/rules/preview", mustJSONBody(t, map[string]any{
		"mode": "match", "pattern": "(", "action": "read",
	}), nil, cookie)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected preview 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestFilterRuleCRUD(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	group, err := st.CreateGroup("Rules Group")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	// Create: the pattern is stored trimmed (case is preserved; matching is
	// case-insensitive at compile time).
	w := performRequest(r, http.MethodPost, "/api/rules", mustJSONBody(t, map[string]any{
		"mode": "match", "pattern": "  Rust  ", "action": "read",
	}), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("create failed: %d %s", w.Code, w.Body.String())
	}
	created := decodeFilterRule(t, w)
	if created.ID == 0 || created.Pattern != "Rust" || created.FeedID != nil || created.GroupID != nil {
		t.Fatalf("created rule = %+v", created)
	}

	w = performRequest(r, http.MethodGet, "/api/rules", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("list failed: %d %s", w.Code, w.Body.String())
	}
	var list filterRuleListEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Total != 1 || len(list.Data) != 1 || list.Data[0].ID != created.ID {
		t.Fatalf("list = %+v", list)
	}

	// Update is a full replacement, including the scope.
	w = performRequest(r, http.MethodPatch, "/api/rules/"+itoa(created.ID), mustJSONBody(t, map[string]any{
		"group_id": group.ID, "mode": "not_match", "pattern": "spam", "action": "bookmark",
	}), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("update failed: %d %s", w.Code, w.Body.String())
	}
	updated := decodeFilterRule(t, w)
	if updated.GroupID == nil || *updated.GroupID != group.ID || updated.FeedID != nil {
		t.Fatalf("updated scope = %+v", updated)
	}
	if updated.Mode != "not_match" || updated.Pattern != "spam" || updated.Action != "bookmark" {
		t.Fatalf("updated fields = %+v", updated)
	}

	// PATCH is a full replacement, so an absent scope id clears the scope back
	// to all feeds.
	w = performRequest(r, http.MethodPatch, "/api/rules/"+itoa(created.ID), mustJSONBody(t, map[string]any{
		"mode": "match", "pattern": "spam", "action": "bookmark",
	}), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("clear scope failed: %d %s", w.Code, w.Body.String())
	}
	cleared := decodeFilterRule(t, w)
	if cleared.FeedID != nil || cleared.GroupID != nil {
		t.Fatalf("scope not cleared: %+v", cleared)
	}

	w = performRequest(r, http.MethodDelete, "/api/rules/"+itoa(created.ID), nil, nil, cookie)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete failed: %d %s", w.Code, w.Body.String())
	}

	w = performRequest(r, http.MethodGet, "/api/rules", nil, nil, cookie)
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list after delete: %v", err)
	}
	if list.Total != 0 {
		t.Fatalf("expected no rules after delete, got %+v", list)
	}
}

func TestFilterRuleNotFound(t *testing.T) {
	r, cookie, _ := newFilterRuleTestRouter(t)
	validBody := map[string]any{"mode": "match", "pattern": "x", "action": "read"}

	tests := []struct {
		method string
		path   string
		body   any
	}{
		{method: http.MethodPatch, path: "/api/rules/999999", body: validBody},
		{method: http.MethodDelete, path: "/api/rules/999999"},
		{method: http.MethodPost, path: "/api/rules/999999/apply"},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			var body io.Reader = strings.NewReader("")
			if tt.body != nil {
				body = mustJSONBody(t, tt.body)
			}
			w := performRequest(r, tt.method, tt.path, body, nil, cookie)
			if w.Code != http.StatusNotFound {
				t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

// setupPreviewFixture creates two feeds in different groups with a mix of
// read, unread and bookmarked items, all with distinct pub dates.
func setupPreviewFixture(t *testing.T, st *store.Store) (group *model.Group, feedA *model.Feed, feedB *model.Feed, items map[string]*model.Item) {
	t.Helper()

	var err error
	group, err = st.CreateGroup("Preview Group")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	feedA, err = st.CreateFeed(group.ID, "Feed A", "https://example.com/a", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed A: %v", err)
	}
	feedB, err = st.CreateFeed(1, "Feed B", "https://example.com/b", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed B: %v", err)
	}

	items = map[string]*model.Item{}
	for _, spec := range []struct {
		feed  *model.Feed
		guid  string
		title string
		pub   int64
	}{
		{feed: feedA, guid: "a1", title: "Rust one", pub: 100},
		{feed: feedA, guid: "a2", title: "Rust two", pub: 200},
		{feed: feedA, guid: "a3", title: "Go one", pub: 300},
		{feed: feedB, guid: "b1", title: "Rust three", pub: 400},
	} {
		item, err := createTestItem(t, st, spec.feed.ID, spec.guid, spec.title, "https://example.com/"+spec.guid, "content", spec.pub)
		if err != nil {
			t.Fatalf("create item %s: %v", spec.guid, err)
		}
		items[spec.title] = item
	}

	if err := st.BatchUpdateItemsUnread([]int64{items["Rust two"].ID}, false); err != nil {
		t.Fatalf("mark Rust two read: %v", err)
	}
	item := items["Rust one"]
	if _, err := st.CreateBookmark(&item.ID, &feedA.ID, item.Link, item.Title, item.Content, item.PubDate, feedA.Name); err != nil {
		t.Fatalf("bookmark Rust one: %v", err)
	}

	return group, feedA, feedB, items
}

func previewRule(t *testing.T, r *gin.Engine, cookie *http.Cookie, body map[string]any) model.FilterRulePreview {
	t.Helper()

	w := performRequest(r, http.MethodPost, "/api/rules/preview", mustJSONBody(t, body), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("preview failed: %d %s", w.Code, w.Body.String())
	}
	var envelope filterPreviewEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode preview: %v (body: %s)", err, w.Body.String())
	}
	return envelope.Data
}

func TestFilterRulePreview(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	group, feedA, feedB, _ := setupPreviewFixture(t, st)

	t.Run("feed scope", func(t *testing.T) {
		preview := previewRule(t, r, cookie, map[string]any{
			"feed_id": feedA.ID, "mode": "match", "pattern": "rust", "action": "read",
		})
		if preview.MatchedTotal != 2 || preview.UnmatchedTotal != 1 || preview.Changed != 1 {
			t.Fatalf("preview = %+v, want matched=2 unmatched=1 changed=1", preview)
		}
		if len(preview.Matched) != 2 || len(preview.Unmatched) != 1 {
			t.Fatalf("preview lists = %+v", preview)
		}
		// Most recent first, with the stored unread state.
		if preview.Matched[0].Title != "Rust two" || preview.Matched[0].Unread {
			t.Errorf("matched[0] = %+v, want read Rust two", preview.Matched[0])
		}
		if preview.Matched[1].Title != "Rust one" || !preview.Matched[1].Unread {
			t.Errorf("matched[1] = %+v, want unread Rust one", preview.Matched[1])
		}
		if preview.Unmatched[0].Title != "Go one" {
			t.Errorf("unmatched[0] = %+v", preview.Unmatched[0])
		}
	})

	t.Run("group scope", func(t *testing.T) {
		preview := previewRule(t, r, cookie, map[string]any{
			"group_id": group.ID, "mode": "match", "pattern": "rust", "action": "read",
		})
		if preview.MatchedTotal != 2 || preview.UnmatchedTotal != 1 || preview.Changed != 1 {
			t.Fatalf("preview = %+v, want matched=2 unmatched=1 changed=1", preview)
		}
	})

	t.Run("all feeds not_match", func(t *testing.T) {
		preview := previewRule(t, r, cookie, map[string]any{
			"mode": "not_match", "pattern": "rust", "action": "read",
		})
		if preview.MatchedTotal != 1 || preview.UnmatchedTotal != 3 || preview.Changed != 1 {
			t.Fatalf("preview = %+v, want matched=1 unmatched=3 changed=1", preview)
		}
		if len(preview.Matched) != 1 || preview.Matched[0].Title != "Go one" {
			t.Fatalf("matched = %+v, want Go one", preview.Matched)
		}
	})

	t.Run("bookmark counts only unbookmarked", func(t *testing.T) {
		preview := previewRule(t, r, cookie, map[string]any{
			"feed_id": feedA.ID, "mode": "match", "pattern": "rust", "action": "bookmark",
		})
		if preview.MatchedTotal != 2 || preview.Changed != 1 {
			t.Fatalf("preview = %+v, want matched=2 changed=1", preview)
		}
	})

	t.Run("drop never changes stored items", func(t *testing.T) {
		preview := previewRule(t, r, cookie, map[string]any{
			"feed_id": feedB.ID, "mode": "match", "pattern": "rust", "action": "drop",
		})
		if preview.MatchedTotal != 1 || preview.Changed != 0 {
			t.Fatalf("preview = %+v, want matched=1 changed=0", preview)
		}
	})
}

func TestFilterRuleApplyRead(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	_, feedA, _, items := setupPreviewFixture(t, st)

	rule, err := st.CreateFilterRule(&feedA.ID, nil, "match", "rust", "read")
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}

	w := performRequest(r, http.MethodPost, "/api/rules/"+itoa(rule.ID)+"/apply", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", w.Code, w.Body.String())
	}
	var applied filterApplyEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	if applied.Data.Changed != 1 {
		t.Fatalf("changed = %d, want 1", applied.Data.Changed)
	}

	item, err := st.GetItem(items["Rust one"].ID)
	if err != nil {
		t.Fatalf("get item: %v", err)
	}
	if item.Unread {
		t.Error("expected Rust one to be marked read")
	}

	// Second apply is a no-op.
	w = performRequest(r, http.MethodPost, "/api/rules/"+itoa(rule.ID)+"/apply", nil, nil, cookie)
	if err := json.Unmarshal(w.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode second apply: %v", err)
	}
	if applied.Data.Changed != 0 {
		t.Fatalf("second changed = %d, want 0", applied.Data.Changed)
	}
}

func TestFilterRuleApplyBookmark(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	_, feedA, _, _ := setupPreviewFixture(t, st)

	rule, err := st.CreateFilterRule(&feedA.ID, nil, "match", "rust", "bookmark")
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}

	w := performRequest(r, http.MethodPost, "/api/rules/"+itoa(rule.ID)+"/apply", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", w.Code, w.Body.String())
	}
	var applied filterApplyEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	// Rust one is already bookmarked by the fixture, Rust two is not.
	if applied.Data.Changed != 1 {
		t.Fatalf("changed = %d, want 1", applied.Data.Changed)
	}

	count, err := st.CountBookmarks(store.ListBookmarksParams{FeedID: &feedA.ID})
	if err != nil {
		t.Fatalf("count bookmarks: %v", err)
	}
	if count != 2 {
		t.Fatalf("bookmark count = %d, want 2", count)
	}
}

func TestFilterRuleApplyDropRejected(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)

	rule, err := st.CreateFilterRule(nil, nil, "match", "rust", "drop")
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}

	w := performRequest(r, http.MethodPost, "/api/rules/"+itoa(rule.ID)+"/apply", nil, nil, cookie)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "drop rules apply to new articles only") {
		t.Fatalf("unexpected message: %s", w.Body.String())
	}
}

func itoa(v int64) string {
	return strconv.FormatInt(v, 10)
}

// The cap is filterPreviewItemLimit rows per side; totals still count every row.
func TestFilterRulePreviewCapsEachListAt50(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	feed, err := st.CreateFeed(1, "Cap Feed", "https://example.com/cap", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	inputs := make([]store.BatchCreateItemInput, 0, 208)
	for i := range 105 {
		inputs = append(inputs, store.BatchCreateItemInput{
			GUID:    fmt.Sprintf("rust-%d", i),
			Title:   fmt.Sprintf("Rust %d", i),
			Link:    fmt.Sprintf("https://example.com/rust/%d", i),
			Content: "c",
			PubDate: int64(1000 + i),
		})
	}
	for i := range 103 {
		inputs = append(inputs, store.BatchCreateItemInput{
			GUID:    fmt.Sprintf("go-%d", i),
			Title:   fmt.Sprintf("Go %d", i),
			Link:    fmt.Sprintf("https://example.com/go/%d", i),
			Content: "c",
			PubDate: int64(2000 + i),
		})
	}
	if _, err := st.BatchCreateItemsIgnore(feed.ID, inputs); err != nil {
		t.Fatalf("create items: %v", err)
	}

	preview := previewRule(t, r, cookie, map[string]any{
		"feed_id": feed.ID, "mode": "match", "pattern": "rust", "action": "read",
	})

	if preview.MatchedTotal != 105 || preview.UnmatchedTotal != 103 || preview.Changed != 105 {
		t.Fatalf("preview totals = %+v, want matched=105 unmatched=103 changed=105", preview)
	}
	if len(preview.Matched) != filterPreviewItemLimit || len(preview.Unmatched) != filterPreviewItemLimit {
		t.Fatalf("preview list lengths = %d/%d, want %d each",
			len(preview.Matched), len(preview.Unmatched), filterPreviewItemLimit)
	}
	// Each side is the most recent page, not the first rows scanned.
	if preview.Matched[0].Title != "Rust 104" || preview.Unmatched[0].Title != "Go 102" {
		t.Fatalf("preview pages are not most-recent-first: %q / %q",
			preview.Matched[0].Title, preview.Unmatched[0].Title)
	}
}

func TestFilterRuleRoutesRequireSession(t *testing.T) {
	h, _ := newFeverTestHandler(t)
	r := h.SetupRouter()

	w := performRequest(r, http.MethodGet, "/api/rules", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without a session, got %d: %s", w.Code, w.Body.String())
	}
}

func TestFilterRuleBookmarkCountsExistingLinkAsBookmarked(t *testing.T) {
	r, cookie, st := newFilterRuleTestRouter(t)
	_, feedA, _, items := setupPreviewFixture(t, st)

	// Rust two has no bookmark by item_id, but an orphan bookmark already holds
	// its unique link. Apply cannot create another bookmark for that link, so
	// the preview must not promise a change either.
	item := items["Rust two"]
	if _, err := st.CreateBookmark(nil, nil, item.Link, "Old snapshot", "old", 1, "Old feed"); err != nil {
		t.Fatalf("create orphan bookmark: %v", err)
	}

	preview := previewRule(t, r, cookie, map[string]any{
		"feed_id": feedA.ID, "mode": "match", "pattern": "rust", "action": "bookmark",
	})
	if preview.MatchedTotal != 2 || preview.Changed != 0 {
		t.Fatalf("preview = %+v, want matched=2 changed=0", preview)
	}

	rule, err := st.CreateFilterRule(&feedA.ID, nil, "match", "rust", "bookmark")
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}
	w := performRequest(r, http.MethodPost, "/api/rules/"+itoa(rule.ID)+"/apply", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", w.Code, w.Body.String())
	}
	var applied filterApplyEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	if applied.Data.Changed != 0 {
		t.Fatalf("apply changed = %d, want 0 (matches preview)", applied.Data.Changed)
	}
}

// Pattern error wording is covered in the filter and store packages; this only
// pins how the handlers surface it: a 400 whose message names the user's
// pattern and never the internal (?i) prefix.
func TestFilterRuleInvalidPatternErrorUsesUserText(t *testing.T) {
	r, cookie, _ := newFilterRuleTestRouter(t)

	for _, path := range []string{"/api/rules", "/api/rules/preview"} {
		t.Run(path, func(t *testing.T) {
			w := performRequest(r, http.MethodPost, path, mustJSONBody(t, map[string]any{
				"mode": "match", "pattern": "(foo", "action": "read",
			}), nil, cookie)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}

			var envelope struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode error response: %v (body: %s)", err, w.Body.String())
			}
			if !strings.HasPrefix(envelope.Error, "invalid pattern: error parsing regexp: ") {
				t.Fatalf("error = %q, want an %q regexp error", envelope.Error, "invalid pattern: ")
			}
			if strings.Contains(envelope.Error, "(?i)") || !strings.Contains(envelope.Error, "(foo") {
				t.Fatalf("error = %q, want it to quote the user's pattern without the internal (?i) prefix", envelope.Error)
			}
		})
	}
}
