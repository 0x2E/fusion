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

func scanItem(row rowScanner) (*model.Item, error) {
	item := &model.Item{}
	var unread int
	if err := row.Scan(&item.ID, &item.FeedID, &item.GUID, &item.Title, &item.Link, &item.Content, &item.PubDate, &unread, &item.CreatedAt); err != nil {
		return nil, err
	}
	item.Unread = intToBool(unread)
	return item, nil
}

func buildItemsFilter(params ListItemsParams) (join, where string, args []any) {
	if params.GroupID != nil {
		join = ` INNER JOIN feeds ON items.feed_id = feeds.id`
	}

	clauses := []string{"1=1"}
	if params.FeedID != nil {
		clauses = append(clauses, "items.feed_id = :feed_id")
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		clauses = append(clauses, "feeds.group_id = :group_id")
		args = append(args, sql.Named("group_id", *params.GroupID))
	}
	if params.Unread != nil {
		clauses = append(clauses, "items.unread = :unread")
		args = append(args, sql.Named("unread", boolToInt(*params.Unread)))
	}

	return join, strings.Join(clauses, " AND "), args
}

func (s *Store) ListItems(params ListItemsParams) ([]*model.Item, error) {
	join, where, args := buildItemsFilter(params)
	query := `
		SELECT items.id, items.feed_id, items.guid, items.title, items.link, items.content, items.pub_date, items.unread, items.created_at
		FROM items` + join + `
		WHERE ` + where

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
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ExistingItemGUIDs returns which of guids already exist for feedID. Chunked
// IN lists keep the query within SQLite's variable limit on large feeds.
func (s *Store) ExistingItemGUIDs(feedID int64, guids []string) (map[string]bool, error) {
	existing := make(map[string]bool)
	for start := 0; start < len(guids); start += idChunkSize {
		chunk := guids[start:min(start+idChunkSize, len(guids))]
		placeholders := make([]string, len(chunk))
		args := make([]any, 0, len(chunk)+1)
		args = append(args, sql.Named("feed_id", feedID))
		for i, guid := range chunk {
			name := fmt.Sprintf("guid_%d", i)
			placeholders[i] = ":" + name
			args = append(args, sql.Named(name, guid))
		}
		rows, err := s.db.Query(`
			SELECT guid
			FROM items
			WHERE feed_id = :feed_id AND guid IN (`+strings.Join(placeholders, ", ")+`)
		`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var guid string
			if err := rows.Scan(&guid); err != nil {
				rows.Close()
				return nil, err
			}
			existing[guid] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return existing, nil
}

func (s *Store) GetItem(id int64) (*model.Item, error) {
	item, err := scanItem(s.db.QueryRow(`
		SELECT id, feed_id, guid, title, link, content, pub_date, unread, created_at
		FROM items
		WHERE id = :id
	`, sql.Named("id", id)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: item", ErrNotFound)
		}
		return nil, fmt.Errorf("get item: %w", err)
	}
	return item, nil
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

const idChunkSize = 500

func forEachIDChunk(ids []int64, visit func(chunkIDs []int64) error) error {
	for start := 0; start < len(ids); start += idChunkSize {
		end := min(start+idChunkSize, len(ids))
		if err := visit(ids[start:end]); err != nil {
			return err
		}
	}
	return nil
}

// BatchUpdateItemsUnread marks multiple items as read/unread.
// IDs are chunked to keep SQL statements bounded and avoid oversized IN clauses.
func (s *Store) BatchUpdateItemsUnread(ids []int64, unread bool) error {
	return forEachIDChunk(ids, func(chunkIDs []int64) error {
		return s.batchUpdateItemsUnreadChunk(chunkIDs, unread)
	})
}

func (s *Store) batchUpdateItemsUnreadChunk(ids []int64, unread bool) error {
	placeholders, idArgs := namedIDArgs("id", ids)
	args := make([]any, 0, len(idArgs)+1)
	args = append(args, sql.Named("unread", boolToInt(unread)))
	args = append(args, idArgs...)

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

// MarkItemsReadBeforeParams marks items read by publication time, falling back
// to crawl time for items without pub_date. FeedID and GroupID narrow the
// scope; nil means every feed.
type MarkItemsReadBeforeParams struct {
	FeedID  *int64
	GroupID *int64
	Before  int64
}

func (s *Store) MarkItemsReadBefore(params MarkItemsReadBeforeParams) error {
	query := `
		UPDATE items
		SET unread = 0
		WHERE (CASE WHEN pub_date > 0 THEN pub_date ELSE created_at END) <= :before`
	args := []any{sql.Named("before", params.Before)}

	if params.FeedID != nil {
		query += ` AND feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		query += ` AND feed_id IN (SELECT id FROM feeds WHERE group_id = :group_id)`
		args = append(args, sql.Named("group_id", *params.GroupID))
	}

	_, err := s.db.Exec(query, args...)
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
		placeholders, idArgs := namedIDArgs("with_id_", params.WithIDs)
		query += fmt.Sprintf(" AND id IN (%s)", strings.Join(placeholders, ","))
		args = append(args, idArgs...)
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
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}

	return items, rows.Err()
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
	join, where, args := buildItemsFilter(params)
	query := `SELECT COUNT(*) FROM items` + join + ` WHERE ` + where

	var count int
	err := s.db.QueryRow(query, args...).Scan(&count)
	return count, err
}
