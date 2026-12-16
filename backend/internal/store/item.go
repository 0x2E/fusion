package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/0x2E/fusion/internal/model"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ListItemsParams specifies filtering and pagination for item queries.
//
// Pointer fields (FeedID, GroupID, Unread) are optional filters - nil means "no filter".
// BeforePubDate/BeforeID form an optional cursor: when both are non-nil, only items
// that follow the (pub_date, id) cursor position in the requested direction are
// returned (nil = first page).
// OrderBy accepts "pub_date" (default) or "created_at".
// SortAsc flips the order from newest-first (default) to oldest-first.
// Limit = 0 means no limit.
type ListItemsParams struct {
	FeedID        *int64
	GroupID       *int64
	Unread        *bool
	Limit         int
	BeforePubDate *int64
	BeforeID      *int64
	OrderBy       string // "pub_date" or "created_at"
	SortAsc       bool
}

func (s *Store) ListItems(params ListItemsParams) ([]*model.Item, error) {
	query := `
		SELECT items.id, items.feed_id, items.guid, items.title, items.link, items.content, items.pub_date, items.unread, items.created_at
		FROM items
	`
	args := []any{}

	// Join feeds table if filtering by GroupID
	if params.GroupID != nil {
		query += ` INNER JOIN feeds ON items.feed_id = feeds.id`
	}

	query += ` WHERE 1=1`

	if params.FeedID != nil {
		query += ` AND items.feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		query += ` AND feeds.group_id = :group_id`
		args = append(args, sql.Named("group_id", *params.GroupID))
	}
	if params.Unread != nil {
		query += ` AND items.unread = :unread`
		args = append(args, sql.Named("unread", boolToInt(*params.Unread)))
	}

	// Cursor pagination: skip items at or before the cursor position, matching
	// the ORDER BY (pub_date, id) tie-break semantics. Ascending order pages
	// forward, so the comparison runs in the same direction as the sort.
	if params.BeforePubDate != nil && params.BeforeID != nil {
		cmp := "<"
		if params.SortAsc {
			cmp = ">"
		}
		query += ` AND (items.pub_date ` + cmp + ` :before_pub_date OR (items.pub_date = :before_pub_date AND items.id ` + cmp + ` :before_id))`
		args = append(args, sql.Named("before_pub_date", *params.BeforePubDate), sql.Named("before_id", *params.BeforeID))
	}

	// ORDER BY cannot use named parameters, validated via allowlist instead
	sortDir := "DESC"
	if params.SortAsc {
		sortDir = "ASC"
	}
	orderBy := "items.pub_date " + sortDir + ", items.id " + sortDir
	if params.OrderBy == "created_at" {
		orderBy = "items.created_at " + sortDir + ", items.id " + sortDir
	}
	query += ` ORDER BY ` + orderBy

	if params.Limit > 0 {
		query += ` LIMIT :limit`
		args = append(args, sql.Named("limit", params.Limit))
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []*model.Item{}
	for rows.Next() {
		i := &model.Item{}
		var unread int
		if err := rows.Scan(&i.ID, &i.FeedID, &i.GUID, &i.Title, &i.Link, &i.Content, &i.PubDate, &unread, &i.CreatedAt); err != nil {
			return nil, err
		}
		i.Unread = intToBool(unread)
		items = append(items, i)
	}
	return items, rows.Err()
}

func (s *Store) GetItem(id int64) (*model.Item, error) {
	i := &model.Item{}
	var unread int
	err := s.db.QueryRow(`
		SELECT id, feed_id, guid, title, link, content, pub_date, unread, created_at
		FROM items
		WHERE id = :id
	`, sql.Named("id", id)).Scan(&i.ID, &i.FeedID, &i.GUID, &i.Title, &i.Link, &i.Content, &i.PubDate, &unread, &i.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: item", ErrNotFound)
		}
		return nil, fmt.Errorf("get item: %w", err)
	}

	i.Unread = intToBool(unread)
	return i, nil
}

func (s *Store) CreateItem(feedID int64, guid, title, link, content string, pubDate int64) (*model.Item, error) {
	result, err := s.db.Exec(`
		INSERT INTO items (feed_id, guid, title, link, content, pub_date)
		VALUES (:feed_id, :guid, :title, :link, :content, :pub_date)
	`, sql.Named("feed_id", feedID), sql.Named("guid", guid), sql.Named("title", title),
		sql.Named("link", link), sql.Named("content", content), sql.Named("pub_date", pubDate))
	if err != nil {
		return nil, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	return s.GetItem(id)
}

type BatchCreateItemInput struct {
	GUID    string
	Title   string
	Link    string
	Content string
	PubDate int64
	// Read stores the item with unread = 0. The zero value keeps the normal
	// unread default, so callers that do not filter need not set it.
	Read bool
	// Bookmark snapshots the item as a bookmark, but only when this batch
	// actually inserted it (an already-stored item is never touched).
	Bookmark bool
}

// BatchCreateItemsIgnore inserts items in one transaction and ignores duplicates by (feed_id, guid).
// Bookmark inputs are snapshotted in the same transaction, for inserted rows only.
// Returns the number of newly inserted rows.
func (s *Store) BatchCreateItemsIgnore(feedID int64, inputs []BatchCreateItemInput) (int, error) {
	if len(inputs) == 0 {
		return 0, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO items (feed_id, guid, title, link, content, pub_date, unread)
		VALUES (:feed_id, :guid, :title, :link, :content, :pub_date, :unread)
		ON CONFLICT(feed_id, guid) DO NOTHING
	`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	feedName := ""
	needsBookmarks := false
	for _, input := range inputs {
		if input.Bookmark {
			needsBookmarks = true
			break
		}
	}
	if needsBookmarks {
		// POST /api/bookmarks snapshots the feed name into the bookmark; do
		// the same here so filter-created bookmarks look identical. The item
		// insert's foreign key guarantees the feed exists, so a missing row is
		// a real error.
		if err := tx.QueryRow(`SELECT name FROM feeds WHERE id = :feed_id`, sql.Named("feed_id", feedID)).Scan(&feedName); err != nil {
			return 0, err
		}
	}

	created := 0
	for _, input := range inputs {
		result, err := stmt.Exec(
			sql.Named("feed_id", feedID),
			sql.Named("guid", input.GUID),
			sql.Named("title", input.Title),
			sql.Named("link", input.Link),
			sql.Named("content", input.Content),
			sql.Named("pub_date", input.PubDate),
			sql.Named("unread", boolToInt(!input.Read)),
		)
		if err != nil {
			return 0, err
		}

		affected, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		if affected == 0 {
			continue
		}
		created++

		if !input.Bookmark {
			continue
		}
		itemID, err := result.LastInsertId()
		if err != nil {
			return 0, err
		}
		if _, err := insertBookmarkSnapshot(tx, bookmarkSnapshot{
			ItemID:   &itemID,
			FeedID:   &feedID,
			Link:     input.Link,
			Title:    input.Title,
			Content:  input.Content,
			PubDate:  input.PubDate,
			FeedName: feedName,
		}, true); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return created, nil
}

func (s *Store) UpdateItemUnread(id int64, unread bool) error {
	result, err := s.db.Exec(`UPDATE items SET unread = :unread WHERE id = :id`,
		sql.Named("unread", boolToInt(unread)), sql.Named("id", id))
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("%w: item", ErrNotFound)
	}
	return nil
}

// BatchUpdateItemsUnread marks multiple items as read/unread.
// IDs are chunked to keep SQL statements bounded and avoid oversized IN clauses.
func (s *Store) BatchUpdateItemsUnread(ids []int64, unread bool) error {
	if len(ids) == 0 {
		return nil
	}

	const chunkSize = 500
	for start := 0; start < len(ids); start += chunkSize {
		end := min(start+chunkSize, len(ids))

		if err := s.batchUpdateItemsUnreadChunk(ids[start:end], unread); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) batchUpdateItemsUnreadChunk(ids []int64, unread bool) error {
	if len(ids) == 0 {
		return nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, sql.Named("unread", boolToInt(unread)))
	for i, id := range ids {
		paramName := fmt.Sprintf("id%d", i)
		placeholders[i] = ":" + paramName
		args = append(args, sql.Named(paramName, id))
	}

	query := fmt.Sprintf(`UPDATE items SET unread = :unread WHERE id IN (%s)`, strings.Join(placeholders, ","))
	_, err := s.db.Exec(query, args...)
	return err
}

// ReadScopeParams selects the "mark all as read" view. FeedID and GroupID
// are mutually exclusive; both nil means every feed. Starred restricts the
// view to unread items that still have a bookmark pointing at them (bookmarks
// whose item was deleted have no read state and are skipped).
type ReadScopeParams struct {
	FeedID  *int64
	GroupID *int64
	Starred bool
}

func buildReadScopeFilter(params ReadScopeParams) (string, []any) {
	clauses := []string{"1 = 1"}
	args := []any{}

	if params.FeedID != nil {
		clauses = append(clauses, "items.feed_id = :feed_id")
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		clauses = append(clauses, "items.feed_id IN (SELECT id FROM feeds WHERE group_id = :group_id)")
		args = append(args, sql.Named("group_id", *params.GroupID))
	}
	if params.Starred {
		clauses = append(clauses, "EXISTS (SELECT 1 FROM bookmarks b WHERE b.item_id = items.id)")
	}

	return strings.Join(clauses, " AND "), args
}

// GetUnreadScopeSummary counts unread items in the view and returns the
// highest item id included. Both come from one SELECT so the client's count
// and cutoff describe the same snapshot, even while pulls are inserting rows.
func (s *Store) GetUnreadScopeSummary(params ReadScopeParams) (*model.ReadScopeSummary, error) {
	where, args := buildReadScopeFilter(params)
	summary := &model.ReadScopeSummary{}
	err := s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(MAX(items.id), 0)
		FROM items
		WHERE items.unread = 1 AND `+where,
		args...,
	).Scan(&summary.Count, &summary.Cutoff)
	if err != nil {
		return nil, fmt.Errorf("get unread scope summary: %w", err)
	}
	return summary, nil
}

// MarkReadScopeUpTo marks unread items in the view read up to cutoff (inclusive).
// The cutoff comes from GetUnreadScopeSummary, so items pulled after the count
// was shown are left alone.
func (s *Store) MarkReadScopeUpTo(params ReadScopeParams, cutoff int64) error {
	where, args := buildReadScopeFilter(params)
	args = append(args, sql.Named("cutoff", cutoff))
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE items.unread = 1
		  AND items.id <= :cutoff
		  AND `+where,
		args...,
	)
	if err != nil {
		return fmt.Errorf("mark read scope: %w", err)
	}
	return nil
}

func (s *Store) MarkFeedAsReadBefore(feedID, before int64) error {
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE feed_id = :feed_id
		  AND (CASE WHEN pub_date > 0 THEN pub_date ELSE created_at END) <= :before
	`, sql.Named("feed_id", feedID), sql.Named("before", before))
	return err
}

func (s *Store) MarkGroupAsReadBefore(groupID, before int64) error {
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE feed_id IN (
			SELECT id
			FROM feeds
			WHERE group_id = :group_id
		)
		  AND (CASE WHEN pub_date > 0 THEN pub_date ELSE created_at END) <= :before
	`, sql.Named("group_id", groupID), sql.Named("before", before))
	return err
}

func (s *Store) MarkAllAsReadBefore(before int64) error {
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE (CASE WHEN pub_date > 0 THEN pub_date ELSE created_at END) <= :before
	`, sql.Named("before", before))
	return err
}

func (s *Store) ListUnreadItemIDs() ([]int64, error) {
	rows, err := s.db.Query(`
		SELECT id
		FROM items
		WHERE unread = 1
		ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

type ListFeverItemsParams struct {
	WithIDs []int64
	SinceID *int64
	MaxID   *int64
	Limit   int
	SortAsc bool
}

func (s *Store) ListFeverItems(params ListFeverItemsParams) ([]*model.Item, error) {
	query := `
		SELECT id, feed_id, guid, title, link, content, pub_date, unread, created_at
		FROM items
		WHERE 1=1
	`
	args := []any{}

	if len(params.WithIDs) > 0 {
		placeholders := make([]string, len(params.WithIDs))
		for i, id := range params.WithIDs {
			name := fmt.Sprintf("with_id_%d", i)
			placeholders[i] = ":" + name
			args = append(args, sql.Named(name, id))
		}
		query += fmt.Sprintf(" AND id IN (%s)", strings.Join(placeholders, ","))
	}

	if params.SinceID != nil {
		query += ` AND id > :since_id`
		args = append(args, sql.Named("since_id", *params.SinceID))
	}

	if params.MaxID != nil {
		query += ` AND id <= :max_id`
		args = append(args, sql.Named("max_id", *params.MaxID))
	}

	orderBy := "DESC"
	if params.SortAsc {
		orderBy = "ASC"
	}
	query += ` ORDER BY id ` + orderBy

	if params.Limit > 0 {
		query += ` LIMIT :limit`
		args = append(args, sql.Named("limit", params.Limit))
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []*model.Item{}
	for rows.Next() {
		i := &model.Item{}
		var unread int
		if err := rows.Scan(&i.ID, &i.FeedID, &i.GUID, &i.Title, &i.Link, &i.Content, &i.PubDate, &unread, &i.CreatedAt); err != nil {
			return nil, err
		}
		i.Unread = intToBool(unread)
		items = append(items, i)
	}

	return items, rows.Err()
}

func (s *Store) ItemExists(feedID int64, guid string) (bool, error) {
	var exists bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM items WHERE feed_id = :feed_id AND guid = :guid)`,
		sql.Named("feed_id", feedID), sql.Named("guid", guid)).Scan(&exists)
	return exists, err
}

type SearchItemResult struct {
	ID      int64  `json:"id"`
	FeedID  int64  `json:"feed_id"`
	Title   string `json:"title"`
	PubDate int64  `json:"pub_date"`
}

func (s *Store) SearchItems(query string, limit int) ([]*SearchItemResult, error) {
	ftsQuery := buildFTSQuery(query)
	if ftsQuery == "" {
		return s.searchItemsLike(query, limit)
	}

	rows, err := s.db.Query(`
		SELECT i.id, i.feed_id, i.title, i.pub_date
		FROM items_fts
		INNER JOIN items i ON i.id = items_fts.rowid
		WHERE items_fts MATCH :query
		ORDER BY i.pub_date DESC, i.id DESC
		LIMIT :limit
	`, sql.Named("query", ftsQuery), sql.Named("limit", limit))
	if err != nil {
		if isFTSSyntaxError(err) {
			return s.searchItemsLike(query, limit)
		}
		return nil, err
	}
	defer rows.Close()

	items := []*SearchItemResult{}
	for rows.Next() {
		i := &SearchItemResult{}
		if err := rows.Scan(&i.ID, &i.FeedID, &i.Title, &i.PubDate); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

// isFTSSyntaxError reports whether SQLite rejected the MATCH expression itself
// (malformed user input) rather than failing to query the index. FTS5 parse
// errors share the generic SQLITE_ERROR code, so their message is the only
// signal the driver exposes.
func isFTSSyntaxError(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code() != sqlite3.SQLITE_ERROR {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "fts5: syntax error") ||
		strings.Contains(msg, "fts5: parser stack overflow") ||
		strings.Contains(msg, "unterminated string") ||
		strings.Contains(msg, "unknown special query")
}

func buildFTSQuery(query string) string {
	parts := strings.Fields(strings.TrimSpace(query))
	if len(parts) == 0 {
		return ""
	}

	terms := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.ReplaceAll(part, `"`, `""`)
		terms = append(terms, `"`+part+`"*`)
	}

	return strings.Join(terms, " AND ")
}

func (s *Store) searchItemsLike(query string, limit int) ([]*SearchItemResult, error) {
	rows, err := s.db.Query(`
		SELECT id, feed_id, title, pub_date
		FROM items
		WHERE title LIKE :query OR content LIKE :query
		ORDER BY pub_date DESC, id DESC
		LIMIT :limit
	`, sql.Named("query", "%"+query+"%"), sql.Named("limit", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []*SearchItemResult{}
	for rows.Next() {
		i := &SearchItemResult{}
		if err := rows.Scan(&i.ID, &i.FeedID, &i.Title, &i.PubDate); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

// CountItems returns the total count of items matching the filter criteria.
func (s *Store) CountItems(params ListItemsParams) (int, error) {
	query := `SELECT COUNT(*) FROM items`
	args := []any{}

	if params.GroupID != nil {
		query += ` INNER JOIN feeds ON items.feed_id = feeds.id`
	}

	query += ` WHERE 1=1`

	if params.FeedID != nil {
		query += ` AND items.feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		query += ` AND feeds.group_id = :group_id`
		args = append(args, sql.Named("group_id", *params.GroupID))
	}
	if params.Unread != nil {
		query += ` AND items.unread = :unread`
		args = append(args, sql.Named("unread", boolToInt(*params.Unread)))
	}

	var count int
	err := s.db.QueryRow(query, args...).Scan(&count)
	return count, err
}
