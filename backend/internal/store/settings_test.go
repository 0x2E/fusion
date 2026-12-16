package store

import (
	"testing"

	"github.com/0x2E/fusion/internal/model"
)

func strPtr(s string) *string { return &s }

func int64Ptr(i int64) *int64 { return &i }

func boolPtr(b bool) *bool { return &b }

func TestGetSettingsEmpty(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.Locale != nil || settings.ArticlePageSize != nil || settings.ArticleOrder != nil ||
		settings.Theme != nil || settings.AutoMarkRead != nil || settings.ShowOnlyUnreadFeeds != nil ||
		settings.ReaderLayout != nil || settings.MarkReadMode != nil {
		t.Errorf("expected all-nil settings on empty database, got %+v", settings)
	}
}

func TestUpdateSettingsPartial(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{Locale: strPtr("de")}); err != nil {
		t.Fatalf("UpdateSettings(locale) failed: %v", err)
	}

	// Push updated_at back so the second update's unixepoch() write is
	// observable even within the same wall-clock second.
	if _, err := store.db.Exec(`UPDATE settings SET updated_at = 1000`); err != nil {
		t.Fatalf("rewind updated_at failed: %v", err)
	}
	first, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() after rewind failed: %v", err)
	}
	if first.UpdatedAt != 1000 {
		t.Fatalf("expected rewound updated_at=1000, got %d", first.UpdatedAt)
	}

	if err := store.UpdateSettings(UpdateSettingsParams{Theme: strPtr("dark")}); err != nil {
		t.Fatalf("UpdateSettings(theme) failed: %v", err)
	}

	second, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() after theme update failed: %v", err)
	}
	if second.Locale == nil || *second.Locale != "de" {
		t.Errorf("expected locale to survive an unrelated update, got %v", second.Locale)
	}
	if second.ArticlePageSize != nil {
		t.Errorf("expected article_page_size to stay unset, got %v", *second.ArticlePageSize)
	}
	if second.Theme == nil || *second.Theme != "dark" {
		t.Errorf("expected theme=dark, got %v", second.Theme)
	}
	if second.UpdatedAt <= first.UpdatedAt {
		t.Errorf("expected updated_at to advance: first=%d second=%d", first.UpdatedAt, second.UpdatedAt)
	}
}

func TestUpdateSettingsAllFields(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	err := store.UpdateSettings(UpdateSettingsParams{
		Locale:              strPtr("zh"),
		ArticlePageSize:     int64Ptr(50),
		ArticleOrder:        strPtr("oldest"),
		Theme:               strPtr("system"),
		AutoMarkRead:        strPtr("open"),
		ShowOnlyUnreadFeeds: boolPtr(true),
		ReaderLayout:        strPtr("center"),
		MarkReadMode:        strPtr("all"),
	})
	if err != nil {
		t.Fatalf("UpdateSettings(all fields) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	want := &model.Settings{Locale: strPtr("zh"), ArticlePageSize: int64Ptr(50), ArticleOrder: strPtr("oldest"), Theme: strPtr("system"), AutoMarkRead: strPtr("open"), ShowOnlyUnreadFeeds: boolPtr(true), ReaderLayout: strPtr("center"), MarkReadMode: strPtr("all"), UpdatedAt: settings.UpdatedAt}
	if *settings.Locale != *want.Locale || *settings.ArticlePageSize != *want.ArticlePageSize ||
		*settings.ArticleOrder != *want.ArticleOrder || *settings.Theme != *want.Theme ||
		*settings.AutoMarkRead != *want.AutoMarkRead ||
		settings.ShowOnlyUnreadFeeds == nil || *settings.ShowOnlyUnreadFeeds != *want.ShowOnlyUnreadFeeds ||
		settings.ReaderLayout == nil || *settings.ReaderLayout != *want.ReaderLayout ||
		settings.MarkReadMode == nil || *settings.MarkReadMode != *want.MarkReadMode {
		t.Errorf("got %+v, want %+v", settings, want)
	}
}

// The all-nil short circuit in UpdateSettings must know every column, or a
// PATCH carrying only this field is silently dropped.
func TestUpdateSettingsAutoMarkReadOnly(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{AutoMarkRead: strPtr("5")}); err != nil {
		t.Fatalf("UpdateSettings(auto_mark_read) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.AutoMarkRead == nil || *settings.AutoMarkRead != "5" {
		t.Fatalf("expected auto_mark_read=\"5\", got %+v", settings)
	}
	if settings.Locale != nil {
		t.Errorf("expected locale to stay unset, got %v", *settings.Locale)
	}
}

func TestUpdateSettingsNoFields(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{}); err != nil {
		t.Fatalf("UpdateSettings(no fields) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.UpdatedAt != 0 {
		t.Errorf("expected a no-op update not to create the row, got updated_at=%d", settings.UpdatedAt)
	}
}

// An explicit "off" is a real choice: it must round-trip as false rather than
// collapsing into the NULL that means "never chosen".
func TestUpdateSettingsShowOnlyUnreadFeedsOnly(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{ShowOnlyUnreadFeeds: boolPtr(true)}); err != nil {
		t.Fatalf("UpdateSettings(show_only_unread_feeds=true) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.ShowOnlyUnreadFeeds == nil || !*settings.ShowOnlyUnreadFeeds {
		t.Fatalf("expected show_only_unread_feeds=true, got %+v", settings)
	}
	if settings.Locale != nil {
		t.Errorf("expected locale to stay unset, got %v", *settings.Locale)
	}

	if err := store.UpdateSettings(UpdateSettingsParams{ShowOnlyUnreadFeeds: boolPtr(false)}); err != nil {
		t.Fatalf("UpdateSettings(show_only_unread_feeds=false) failed: %v", err)
	}

	settings, err = store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() after false failed: %v", err)
	}
	if settings.ShowOnlyUnreadFeeds == nil || *settings.ShowOnlyUnreadFeeds {
		t.Fatalf("expected show_only_unread_feeds=false to persist, got %+v", settings)
	}
}

// The all-nil short circuit and the upsert must know every column, or a PATCH
// carrying only this field is silently dropped.
func TestUpdateSettingsArticleOrderOnly(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{ArticleOrder: strPtr("oldest")}); err != nil {
		t.Fatalf("UpdateSettings(article_order) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.ArticleOrder == nil || *settings.ArticleOrder != "oldest" {
		t.Fatalf("expected article_order=\"oldest\", got %+v", settings)
	}
	if settings.Locale != nil {
		t.Errorf("expected locale to stay unset, got %v", *settings.Locale)
	}
}

// The all-nil short circuit and the upsert must know every column, or a PATCH
// carrying only this field is silently dropped.
func TestUpdateSettingsReaderLayoutOnly(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{ReaderLayout: strPtr("center")}); err != nil {
		t.Fatalf("UpdateSettings(reader_layout) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.ReaderLayout == nil || *settings.ReaderLayout != "center" {
		t.Fatalf("expected reader_layout=\"center\", got %+v", settings)
	}
	if settings.Locale != nil {
		t.Errorf("expected locale to stay unset, got %v", *settings.Locale)
	}
}

// The all-nil short circuit and the upsert must know every column, or a PATCH
// carrying only this field is silently dropped.
func TestUpdateSettingsMarkReadModeOnly(t *testing.T) {
	store, _ := setupTestDB(t)
	defer closeStore(t, store)

	if err := store.UpdateSettings(UpdateSettingsParams{MarkReadMode: strPtr("all")}); err != nil {
		t.Fatalf("UpdateSettings(mark_read_mode) failed: %v", err)
	}

	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings() failed: %v", err)
	}
	if settings.MarkReadMode == nil || *settings.MarkReadMode != "all" {
		t.Fatalf("expected mark_read_mode=\"all\", got %+v", settings)
	}
	if settings.Locale != nil {
		t.Errorf("expected locale to stay unset, got %v", *settings.Locale)
	}
}
