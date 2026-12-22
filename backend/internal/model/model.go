package model

// Group represents a feed group.
type Group struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// Feed represents an RSS/Atom feed.
type Feed struct {
	ID                     int64  `json:"id"`
	GroupID                int64  `json:"group_id"`
	Name                   string `json:"name"`
	Link                   string `json:"link"`
	SiteURL                string `json:"site_url,omitempty"`
	Suspended              bool   `json:"suspended"`
	Proxy                  string `json:"proxy,omitempty"`
	RefreshIntervalSeconds *int64 `json:"refresh_interval_seconds,omitempty"`
	FetchFullContent       bool   `json:"fetch_full_content"`
	CreatedAt              int64  `json:"created_at"`
	UpdatedAt              int64  `json:"updated_at"`

	FetchState FeedFetchState `json:"fetch_state"`

	UnreadCount int64 `json:"unread_count"`
	ItemCount   int64 `json:"item_count"`
}

// FeedFetchState stores runtime pull metadata for a feed.
// Time fields are Unix seconds; 0 means unknown/unset.
type FeedFetchState struct {
	// ETag is used for If-None-Match conditional requests.
	ETag string `json:"etag,omitempty"`
	// LastModified stores raw HTTP Last-Modified for If-Modified-Since.
	LastModified string `json:"last_modified,omitempty"`
	// CacheControl stores raw HTTP Cache-Control value.
	CacheControl string `json:"cache_control,omitempty"`
	// ExpiresAt is parsed from the HTTP Expires header.
	ExpiresAt int64 `json:"expires_at"`
	// LastCheckedAt is the last fetch attempt time (success or failure).
	LastCheckedAt int64 `json:"last_checked_at"`
	// NextCheckAt is the earliest next fetch time decided by pull policy.
	NextCheckAt int64 `json:"next_check_at"`
	// LastHTTPStatus is the last HTTP status code observed during fetch.
	LastHTTPStatus int `json:"last_http_status"`
	// RetryAfterUntil is derived from Retry-After and blocks fetch before this time.
	RetryAfterUntil int64 `json:"retry_after_until"`
	// LastSuccessAt is the last successful check time (includes 200 and 304).
	LastSuccessAt int64 `json:"last_success_at"`
	// LastErrorAt is the most recent fetch failure time.
	LastErrorAt int64 `json:"last_error_at"`
	// LastError keeps the latest fetch error message.
	LastError string `json:"last_error,omitempty"`
	// ConsecutiveFailures is reset on success and incremented on each failure.
	ConsecutiveFailures int64 `json:"consecutive_failures"`
}

// Item represents a feed item.
type Item struct {
	ID        int64  `json:"id"`
	FeedID    int64  `json:"feed_id"`
	GUID      string `json:"guid"`
	Title     string `json:"title"`
	Link      string `json:"link"`
	Content   string `json:"content"`
	PubDate   int64  `json:"pub_date"`
	Unread    bool   `json:"unread"`
	CreatedAt int64  `json:"created_at"`
}

// FilterRule is a title regex rule scoped to all feeds, one group, or one feed.
// FeedID and GroupID are mutually exclusive and both nil means "all feeds".
type FilterRule struct {
	ID        int64  `json:"id"`
	FeedID    *int64 `json:"feed_id"`
	GroupID   *int64 `json:"group_id"`
	Mode      string `json:"mode"`
	Pattern   string `json:"pattern"`
	Action    string `json:"action"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// FilterPreviewItem is the trimmed item projection the rule preview shows.
type FilterPreviewItem struct {
	ID      int64  `json:"id"`
	FeedID  int64  `json:"feed_id"`
	Title   string `json:"title"`
	PubDate int64  `json:"pub_date"`
	Unread  bool   `json:"unread"`
}

// FilterRulePreview is the unsaved rule evaluated against stored items.
// Matched/Unmatched hold only the most recent page of each; the totals count
// every stored item in scope.
type FilterRulePreview struct {
	MatchedTotal   int                  `json:"matched_total"`
	UnmatchedTotal int                  `json:"unmatched_total"`
	Changed        int                  `json:"changed"`
	Matched        []*FilterPreviewItem `json:"matched"`
	Unmatched      []*FilterPreviewItem `json:"unmatched"`
}

// FilterRuleApplyResult reports how many stored items an apply changed.
type FilterRuleApplyResult struct {
	Changed int64 `json:"changed"`
}

// Settings holds the user's synced preferences. A nil field means the user
// has never explicitly chosen a value (clients fall back to their own default).
type Settings struct {
	Locale              *string `json:"locale"`
	ArticlePageSize     *int64  `json:"article_page_size"`
	ArticleOrder        *string `json:"article_order"`
	Theme               *string `json:"theme"`
	AutoMarkRead        *string `json:"auto_mark_read"`
	ShowOnlyUnreadFeeds *bool   `json:"show_only_unread_feeds"`
	ReaderLayout        *string `json:"reader_layout"`
	MarkReadMode        *string `json:"mark_read_mode"`
	UpdatedAt           int64   `json:"updated_at"`
}

// ReadScopeSummary is the server snapshot behind the header mark-as-read
// menu: Count is the number of unread items in the current view and Cutoff is
// the highest item id it included. Marking read up to Cutoff excludes items
// pulled after the snapshot.
type ReadScopeSummary struct {
	Count  int64 `json:"count"`
	Cutoff int64 `json:"cutoff"`
}

// Bookmark represents a saved item snapshot.
type Bookmark struct {
	ID       int64  `json:"id"`
	ItemID   *int64 `json:"item_id"` // nullable
	Link     string `json:"link"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	PubDate  int64  `json:"pub_date"`
	FeedName string `json:"feed_name"`
	// FeedID is a soft association to the source feed used for filtering. It is
	// nil for orphaned bookmarks whose feed/item no longer exists; the bookmark
	// itself always survives such deletions (it is a content snapshot).
	FeedID *int64 `json:"feed_id"`
	// Unread mirrors the linked item's unread state (false for orphans).
	Unread    bool  `json:"unread"`
	CreatedAt int64 `json:"created_at"`
}
