package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/0x2E/fusion/internal/model"
)

// GetSettings returns the singleton settings row. A missing row is not an
// error: it means no preference was ever saved, so all fields stay nil.
func (s *Store) GetSettings() (*model.Settings, error) {
	settings := &model.Settings{}
	var showOnlyUnreadFeeds sql.NullInt64
	err := s.db.QueryRow(`
		SELECT locale, article_page_size, article_order, theme, auto_mark_read, show_only_unread_feeds, reader_layout, mark_read_mode, updated_at
		FROM settings
		WHERE id = 1
	`).Scan(&settings.Locale, &settings.ArticlePageSize, &settings.ArticleOrder, &settings.Theme, &settings.AutoMarkRead, &showOnlyUnreadFeeds, &settings.ReaderLayout, &settings.MarkReadMode, &settings.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return settings, nil
		}
		return nil, fmt.Errorf("get settings: %w", err)
	}
	if showOnlyUnreadFeeds.Valid {
		enabled := intToBool(int(showOnlyUnreadFeeds.Int64))
		settings.ShowOnlyUnreadFeeds = &enabled
	}
	return settings, nil
}

// UpdateSettingsParams supports partial updates. Only non-nil fields will be
// updated; nil means "leave unchanged".
type UpdateSettingsParams struct {
	Locale              *string
	ArticlePageSize     *int64
	ArticleOrder        *string
	Theme               *string
	AutoMarkRead        *string
	ShowOnlyUnreadFeeds *bool
	ReaderLayout        *string
	MarkReadMode        *string
}

// UpdateSettings upserts the singleton settings row. Fields set to nil keep
// their stored value via COALESCE (excluded.* is the proposed insert row, so a
// NULL there means "not provided in this request"). A nil pointer argument is
// passed through to SQL as NULL by database/sql.
func (s *Store) UpdateSettings(params UpdateSettingsParams) error {
	if params.Locale == nil && params.ArticlePageSize == nil && params.ArticleOrder == nil &&
		params.Theme == nil && params.AutoMarkRead == nil && params.ShowOnlyUnreadFeeds == nil &&
		params.ReaderLayout == nil && params.MarkReadMode == nil {
		return nil
	}

	// Booleans are stored as INTEGER 0/1 throughout the store; convert at the
	// bind so the column type does not depend on the driver's bool handling.
	var showOnlyUnreadFeeds *int
	if params.ShowOnlyUnreadFeeds != nil {
		enabled := boolToInt(*params.ShowOnlyUnreadFeeds)
		showOnlyUnreadFeeds = &enabled
	}

	_, err := s.db.Exec(`
		INSERT INTO settings (id, locale, article_page_size, article_order, theme, auto_mark_read, show_only_unread_feeds, reader_layout, mark_read_mode)
		VALUES (1, :locale, :article_page_size, :article_order, :theme, :auto_mark_read, :show_only_unread_feeds, :reader_layout, :mark_read_mode)
		ON CONFLICT (id) DO UPDATE SET
			locale = COALESCE(excluded.locale, settings.locale),
			article_page_size = COALESCE(excluded.article_page_size, settings.article_page_size),
			article_order = COALESCE(excluded.article_order, settings.article_order),
			theme = COALESCE(excluded.theme, settings.theme),
			auto_mark_read = COALESCE(excluded.auto_mark_read, settings.auto_mark_read),
			show_only_unread_feeds = COALESCE(excluded.show_only_unread_feeds, settings.show_only_unread_feeds),
			reader_layout = COALESCE(excluded.reader_layout, settings.reader_layout),
			mark_read_mode = COALESCE(excluded.mark_read_mode, settings.mark_read_mode),
			updated_at = unixepoch()
	`,
		sql.Named("locale", params.Locale),
		sql.Named("article_page_size", params.ArticlePageSize),
		sql.Named("article_order", params.ArticleOrder),
		sql.Named("theme", params.Theme),
		sql.Named("auto_mark_read", params.AutoMarkRead),
		sql.Named("show_only_unread_feeds", showOnlyUnreadFeeds),
		sql.Named("reader_layout", params.ReaderLayout),
		sql.Named("mark_read_mode", params.MarkReadMode),
	)
	if err != nil {
		return fmt.Errorf("update settings: %w", err)
	}
	return nil
}
