package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type settingsEnvelope struct {
	Data struct {
		Locale              *string `json:"locale"`
		ArticlePageSize     *int64  `json:"article_page_size"`
		ArticleOrder        *string `json:"article_order"`
		Theme               *string `json:"theme"`
		AutoMarkRead        *string `json:"auto_mark_read"`
		ShowOnlyUnreadFeeds *bool   `json:"show_only_unread_feeds"`
		ReaderLayout        *string `json:"reader_layout"`
		MarkReadMode        *string `json:"mark_read_mode"`
		UpdatedAt           int64   `json:"updated_at"`
	} `json:"data"`
}

func decodeSettings(t *testing.T, w *httptest.ResponseRecorder) settingsEnvelope {
	t.Helper()

	var envelope settingsEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode settings response failed: %v (body: %s)", err, w.Body.String())
	}
	return envelope
}

// newSettingsTestRouter returns the full router plus a valid session cookie.
func newSettingsTestRouter(t *testing.T) (*gin.Engine, *http.Cookie) {
	t.Helper()

	h, _ := newFeverTestHandler(t) // password: "secret"
	r := h.SetupRouter()

	w := performRequest(r, http.MethodPost, "/api/sessions", mustJSONBody(t, map[string]string{"password": "secret"}), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", w.Code, w.Body.String())
	}

	cookies := w.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected a session cookie after login")
	}
	return r, cookies[0]
}

func TestGetSettingsEmpty(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodGet, "/api/settings", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.Locale != nil || settings.ArticlePageSize != nil || settings.ArticleOrder != nil ||
		settings.Theme != nil || settings.AutoMarkRead != nil || settings.ShowOnlyUnreadFeeds != nil ||
		settings.ReaderLayout != nil || settings.MarkReadMode != nil {
		t.Errorf("expected all-null settings, got %+v", settings)
	}

	// Pointer decoding cannot distinguish a missing key from a JSON null, so
	// assert on the raw body that every key is explicitly present.
	for _, key := range []string{
		`"locale":null`, `"article_page_size":null`, `"article_order":null`, `"theme":null`, `"auto_mark_read":null`,
		`"show_only_unread_feeds":null`, `"reader_layout":null`, `"mark_read_mode":null`,
	} {
		if !strings.Contains(w.Body.String(), key) {
			t.Errorf("expected body to contain %s, got %s", key, w.Body.String())
		}
	}
}

func TestUpdateSettingsExplicitNullLeavesValueUnchanged(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"locale":"de"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH locale: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"locale":null,"theme":"dark","article_order":null,"auto_mark_read":null,"reader_layout":null}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH null locale: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.Locale == nil || *settings.Locale != "de" {
		t.Errorf("expected explicit null to leave locale unchanged, got %+v", settings)
	}
	if settings.Theme == nil || *settings.Theme != "dark" {
		t.Errorf("expected theme=dark, got %+v", settings)
	}
	if settings.AutoMarkRead != nil {
		t.Errorf("expected explicit null to leave auto_mark_read unchanged, got %+v", settings)
	}
	if settings.ArticleOrder != nil {
		t.Errorf("expected explicit null to leave article_order unchanged, got %+v", settings)
	}
	if settings.ReaderLayout != nil {
		t.Errorf("expected explicit null to leave reader_layout unchanged, got %+v", settings)
	}
}

func TestSettingsRequireAuth(t *testing.T) {
	r, _ := newSettingsTestRouter(t)

	for _, method := range []string{http.MethodGet, http.MethodPatch} {
		w := performRequest(r, method, "/api/settings", nil, nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s without cookie: expected 401, got %d", method, w.Code)
		}
	}
}

func TestUpdateSettingsSingleField(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"locale":"de"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH locale: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings := decodeSettings(t, w).Data
	if settings.Locale == nil || *settings.Locale != "de" {
		t.Errorf("PATCH locale: expected locale=de in response, got %+v", settings)
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"theme":"dark"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH theme: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.Locale == nil || *settings.Locale != "de" {
		t.Errorf("PATCH theme: expected locale to survive, got %+v", settings)
	}
	if settings.Theme == nil || *settings.Theme != "dark" {
		t.Errorf("PATCH theme: expected theme=dark, got %+v", settings)
	}

	w = performRequest(r, http.MethodGet, "/api/settings", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("GET after updates: expected 200, got %d", w.Code)
	}
	settings = decodeSettings(t, w).Data
	if settings.UpdatedAt == 0 {
		t.Error("expected updated_at to be set once a preference is stored")
	}
}

func TestUpdateSettingsValidation(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	tests := []struct {
		name string
		body string
		want string
	}{
		{"invalid locale", `{"locale":"xx"}`, "invalid locale"},
		{"empty locale", `{"locale":""}`, "invalid locale"},
		{"locale wrong type", `{"locale":5}`, "invalid request"},
		{"page size below range", `{"article_page_size":0}`, "invalid article_page_size"},
		{"page size above range", `{"article_page_size":101}`, "invalid article_page_size"},
		{"negative page size", `{"article_page_size":-10}`, "invalid article_page_size"},
		{"page size as string", `{"article_page_size":"20"}`, "invalid request"},
		{"invalid theme", `{"theme":"blue"}`, "invalid theme"},
		{"empty theme", `{"theme":""}`, "invalid theme"},
		{"invalid article order", `{"article_order":"sideways"}`, "invalid article_order"},
		{"empty article order", `{"article_order":""}`, "invalid article_order"},
		{"article order wrong type", `{"article_order":1}`, "invalid request"},
		{"invalid auto mark read", `{"auto_mark_read":"sometimes"}`, "invalid auto_mark_read"},
		{"empty auto mark read", `{"auto_mark_read":""}`, "invalid auto_mark_read"},
		{"auto mark read wrong type", `{"auto_mark_read":5}`, "invalid request"},
		{"auto mark read numeric delay not in set", `{"auto_mark_read":"15"}`, "invalid auto_mark_read"},
		{"invalid reader layout", `{"reader_layout":"wide"}`, "invalid reader_layout"},
		{"empty reader layout", `{"reader_layout":""}`, "invalid reader_layout"},
		{"reader layout wrong type", `{"reader_layout":1}`, "invalid request"},
		{"invalid mark read mode", `{"mark_read_mode":"everything"}`, "invalid mark_read_mode"},
		{"empty mark read mode", `{"mark_read_mode":""}`, "invalid mark_read_mode"},
		{"mark read mode wrong type", `{"mark_read_mode":1}`, "invalid request"},
		{"show only unread as string", `{"show_only_unread_feeds":"true"}`, "invalid request"},
		{"show only unread as number", `{"show_only_unread_feeds":1}`, "invalid request"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(tt.body), nil, cookie)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
			var errBody struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &errBody); err != nil {
				t.Fatalf("decode error body failed: %v", err)
			}
			if errBody.Error != tt.want {
				t.Errorf("expected error %q, got %q", tt.want, errBody.Error)
			}
		})
	}
}

func TestUpdateSettingsCustomPageSize(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	// The five-option list is a frontend UI choice; any value the items API
	// can serve (1..maxListLimit) must roundtrip.
	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"article_page_size":25}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH custom page size: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.ArticlePageSize == nil || *settings.ArticlePageSize != 25 {
		t.Errorf("expected article_page_size=25, got %+v", settings)
	}

	w = performRequest(r, http.MethodGet, "/api/settings", nil, nil, cookie)
	settings = decodeSettings(t, w).Data
	if settings.ArticlePageSize == nil || *settings.ArticlePageSize != 25 {
		t.Errorf("expected article_page_size=25 after GET, got %+v", settings)
	}
}

func TestUpdateSettingsEmptyBody(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.Locale != nil || settings.ArticlePageSize != nil || settings.ArticleOrder != nil ||
		settings.Theme != nil || settings.AutoMarkRead != nil || settings.ShowOnlyUnreadFeeds != nil ||
		settings.ReaderLayout != nil || settings.MarkReadMode != nil {
		t.Errorf("expected empty PATCH to be a no-op, got %+v", settings)
	}
	if settings.UpdatedAt != 0 {
		t.Errorf("expected empty PATCH not to create the row, got updated_at=%d", settings.UpdatedAt)
	}
}

// A PATCH that only sets auto_mark_read used to be swallowed by the store's
// all-nil short circuit (which only knew the original three fields).
func TestUpdateSettingsAutoMarkReadSingleField(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"auto_mark_read":"10"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH auto_mark_read: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings := decodeSettings(t, w).Data
	if settings.AutoMarkRead == nil || *settings.AutoMarkRead != "10" {
		t.Fatalf("expected auto_mark_read=\"10\" in response, got %+v", settings)
	}
	if settings.UpdatedAt == 0 {
		t.Error("expected the row to be created by a new-field-only PATCH")
	}

	// Round-trip through GET, and confirm the value survives an unrelated PATCH.
	w = performRequest(r, http.MethodGet, "/api/settings", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("GET: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.AutoMarkRead == nil || *settings.AutoMarkRead != "10" {
		t.Errorf("expected auto_mark_read=\"10\" after GET, got %+v", settings)
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"locale":"de"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH locale: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.AutoMarkRead == nil || *settings.AutoMarkRead != "10" {
		t.Errorf("expected auto_mark_read to survive an unrelated PATCH, got %+v", settings)
	}
}

// A PATCH that only sets show_only_unread_feeds must create the row (the
// store's all-nil short circuit has to know the column) and false must stay a
// real value, not fall back to the never-chosen NULL.
func TestUpdateSettingsShowOnlyUnreadFeedsSingleField(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"show_only_unread_feeds":true}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH show_only_unread_feeds: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings := decodeSettings(t, w).Data
	if settings.ShowOnlyUnreadFeeds == nil || !*settings.ShowOnlyUnreadFeeds {
		t.Fatalf("expected show_only_unread_feeds=true in response, got %+v", settings)
	}
	if settings.UpdatedAt == 0 {
		t.Error("expected the row to be created by a new-field-only PATCH")
	}

	// Round-trip through GET, and confirm the value survives an unrelated PATCH.
	w = performRequest(r, http.MethodGet, "/api/settings", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("GET: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.ShowOnlyUnreadFeeds == nil || !*settings.ShowOnlyUnreadFeeds {
		t.Errorf("expected show_only_unread_feeds=true after GET, got %+v", settings)
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"locale":"de"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH locale: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.ShowOnlyUnreadFeeds == nil || !*settings.ShowOnlyUnreadFeeds {
		t.Errorf("expected show_only_unread_feeds to survive an unrelated PATCH, got %+v", settings)
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"show_only_unread_feeds":false}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH show_only_unread_feeds=false: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.ShowOnlyUnreadFeeds == nil || *settings.ShowOnlyUnreadFeeds {
		t.Errorf("expected show_only_unread_feeds=false in response, got %+v", settings)
	}
}

func TestUpdateSettingsArticleOrderSingleField(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"article_order":"oldest"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH article_order: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings := decodeSettings(t, w).Data
	if settings.ArticleOrder == nil || *settings.ArticleOrder != "oldest" {
		t.Fatalf("expected article_order=\"oldest\" in response, got %+v", settings)
	}
	if settings.UpdatedAt == 0 {
		t.Error("expected the row to be created by a new-field-only PATCH")
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"theme":"dark"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH theme: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.ArticleOrder == nil || *settings.ArticleOrder != "oldest" {
		t.Errorf("expected article_order to survive an unrelated PATCH, got %+v", settings)
	}
}

// An explicit null must not clear a stored true (the COALESCE path).
func TestUpdateSettingsShowOnlyUnreadFeedsExplicitNull(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"show_only_unread_feeds":true}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH true: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"show_only_unread_feeds":null}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH null: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.ShowOnlyUnreadFeeds == nil || !*settings.ShowOnlyUnreadFeeds {
		t.Errorf("expected explicit null to leave show_only_unread_feeds unchanged, got %+v", settings)
	}
}

func TestUpdateSettingsReaderLayoutSingleField(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"reader_layout":"center"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH reader_layout: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings := decodeSettings(t, w).Data
	if settings.ReaderLayout == nil || *settings.ReaderLayout != "center" {
		t.Fatalf("expected reader_layout=\"center\" in response, got %+v", settings)
	}
	if settings.UpdatedAt == 0 {
		t.Error("expected the row to be created by a new-field-only PATCH")
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"theme":"dark"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH theme: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.ReaderLayout == nil || *settings.ReaderLayout != "center" {
		t.Errorf("expected reader_layout to survive an unrelated PATCH, got %+v", settings)
	}
}

// An explicit null must not clear a stored layout (the COALESCE path).
func TestUpdateSettingsReaderLayoutExplicitNull(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"reader_layout":"center"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH center: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"reader_layout":null}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH null: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.ReaderLayout == nil || *settings.ReaderLayout != "center" {
		t.Errorf("expected explicit null to leave reader_layout unchanged, got %+v", settings)
	}
}

func TestUpdateSettingsMarkReadModeSingleField(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"mark_read_mode":"all"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH mark_read_mode: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings := decodeSettings(t, w).Data
	if settings.MarkReadMode == nil || *settings.MarkReadMode != "all" {
		t.Fatalf("expected mark_read_mode=\"all\" in response, got %+v", settings)
	}
	if settings.UpdatedAt == 0 {
		t.Error("expected the row to be created by a new-field-only PATCH")
	}

	w = performRequest(r, http.MethodGet, "/api/settings", nil, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("GET: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.MarkReadMode == nil || *settings.MarkReadMode != "all" {
		t.Errorf("expected mark_read_mode=\"all\" after GET, got %+v", settings)
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"locale":"de"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH locale: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	settings = decodeSettings(t, w).Data
	if settings.MarkReadMode == nil || *settings.MarkReadMode != "all" {
		t.Errorf("expected mark_read_mode to survive an unrelated PATCH, got %+v", settings)
	}
}

// An explicit null must not clear a stored mode (the COALESCE path).
func TestUpdateSettingsMarkReadModeExplicitNull(t *testing.T) {
	r, cookie := newSettingsTestRouter(t)

	w := performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"mark_read_mode":"all"}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH all: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	w = performRequest(r, http.MethodPatch, "/api/settings", strings.NewReader(`{"mark_read_mode":null}`), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH null: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	settings := decodeSettings(t, w).Data
	if settings.MarkReadMode == nil || *settings.MarkReadMode != "all" {
		t.Errorf("expected explicit null to leave mark_read_mode unchanged, got %+v", settings)
	}
}
