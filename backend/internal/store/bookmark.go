package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/0x2E/fusion/internal/model"
)

// ListBookmarksParams specifies filtering and pagination for bookmark queries.
//
// Pointer fields (FeedID, GroupID) are optional filters - nil means "no filter".
// BeforeCreatedAt/BeforeID form an optional cursor: when both are non-nil, only
// bookmarks that follow the (created_at, id) cursor position in the requested
// direction are returned (nil = first page). Limit = 0 means no limit.
type ListBookmarksParams struct {
	FeedID          *int64
	GroupID         *int64
	Limit           int
	BeforeCreatedAt *int64
	BeforeID        *int64
	SortAsc         bool
}

const bookmarkSelectColumns = `b.id, b.item_id, COALESCE(b.link, '') AS link,
	b.title, b.content, b.pub_date, b.feed_name, b.feed_id, b.created_at,
	COALESCE(i.unread, 0) AS unread`

func scanBookmark(row rowScanner) (*model.Bookmark, error) {
	b := &model.Bookmark{}
	var unread int
	if err := row.Scan(&b.ID, &b.ItemID, &b.Link, &b.Title, &b.Content, &b.PubDate, &b.FeedName, &b.FeedID, &b.CreatedAt, &unread); err != nil {
		return nil, err
	}
	b.Unread = intToBool(unread)
	return b, nil
}

func (s *Store) ListBookmarks(params ListBookmarksParams) ([]*model.Bookmark, error) {
	query := `
		SELECT ` + bookmarkSelectColumns + `
		FROM bookmarks b
	`
	args := []any{}

	// Join feeds table only when filtering by GroupID.
	if params.GroupID != nil {
		query += ` INNER JOIN feeds ON feeds.id = b.feed_id`
	}
	// Unread state comes from the linked item; orphaned bookmarks read as 0.
	query += ` LEFT JOIN items i ON i.id = b.item_id`

	query += ` WHERE 1=1`

	if params.FeedID != nil {
		query += ` AND b.feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		query += ` AND feeds.group_id = :group_id`
		args = append(args, sql.Named("group_id", *params.GroupID))
	}

	// Cursor pagination: skip bookmarks at or before the cursor position, matching
	// the ORDER BY (created_at, id) tie-break semantics. Ascending order pages
	// forward, so the comparison runs in the same direction as the sort.
	if params.BeforeCreatedAt != nil && params.BeforeID != nil {
		cmp := "<"
		if params.SortAsc {
			cmp = ">"
		}
		query += ` AND (b.created_at ` + cmp + ` :before_created_at OR (b.created_at = :before_created_at AND b.id ` + cmp + ` :before_id))`
		args = append(args, sql.Named("before_created_at", *params.BeforeCreatedAt), sql.Named("before_id", *params.BeforeID))
	}

	sortDir := "DESC"
	if params.SortAsc {
		sortDir = "ASC"
	}
	query += ` ORDER BY b.created_at ` + sortDir + `, b.id ` + sortDir

	if params.Limit > 0 {
		query += ` LIMIT :limit`
		args = append(args, sql.Named("limit", params.Limit))
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bookmarks := []*model.Bookmark{}
	for rows.Next() {
		b, err := scanBookmark(rows)
		if err != nil {
			return nil, err
		}
		bookmarks = append(bookmarks, b)
	}
	return bookmarks, rows.Err()
}

func (s *Store) GetBookmark(id int64) (*model.Bookmark, error) {
	b, err := scanBookmark(s.db.QueryRow(`
		SELECT `+bookmarkSelectColumns+`
		FROM bookmarks b
		LEFT JOIN items i ON i.id = b.item_id
		WHERE b.id = :id
	`, sql.Named("id", id)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: bookmark", ErrNotFound)
		}
		return nil, fmt.Errorf("get bookmark: %w", err)
	}
	return b, nil
}

// FindBookmarkForItem looks up the bookmark that represents an item under the
// bookmark identity rule: a matching item_id, or an equal non-empty link. A
// nil itemID searches by link only, and an empty link never matches by link.
func (s *Store) FindBookmarkForItem(itemID *int64, link string) (*model.Bookmark, error) {
	if itemID == nil && link == "" {
		return nil, fmt.Errorf("%w: bookmark", ErrNotFound)
	}

	clauses := []string{}
	args := []any{}
	if itemID != nil {
		clauses = append(clauses, "b.item_id = :item_id")
		args = append(args, sql.Named("item_id", *itemID))
	}
	if link != "" {
		clauses = append(clauses, "b.link = :link")
		args = append(args, sql.Named("link", link))
	}

	b, err := scanBookmark(s.db.QueryRow(`
		SELECT `+bookmarkSelectColumns+`
		FROM bookmarks b
		LEFT JOIN items i ON i.id = b.item_id
		WHERE `+strings.Join(clauses, " OR ")+`
		ORDER BY b.id
		LIMIT 1
	`, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: bookmark", ErrNotFound)
		}
		return nil, fmt.Errorf("find bookmark: %w", err)
	}
	return b, nil
}

// bookmarkMatchesItemSQL is the SQL form of the bookmark identity rule, shared
// by every query that asks whether a bookmark belongs to an item.
func bookmarkMatchesItemSQL(bookmarkAlias, itemAlias string) string {
	return fmt.Sprintf("(%s.item_id = %s.id OR (%s.link <> '' AND %s.link = %s.link))",
		bookmarkAlias, itemAlias, bookmarkAlias, bookmarkAlias, itemAlias)
}

// bookmarkSnapshot is the set of values copied into a bookmark. Manual saves,
// pull rules and apply all create snapshots through insertBookmarkSnapshot, so
// the copied fields cannot drift between those paths.
type bookmarkSnapshot struct {
	ItemID   *int64
	FeedID   *int64
	Link     string
	Title    string
	Content  string
	PubDate  int64
	FeedName string
}

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// insertBookmarkSnapshot writes one snapshot. An empty link is stored as NULL
// so multiple linkless articles can each keep their own bookmark. ignoreExisting
// skips a snapshot when the bookmark already belongs to the same item or link,
// which is what automated creation wants.
func insertBookmarkSnapshot(execer sqlExecer, snapshot bookmarkSnapshot, ignoreExisting bool) (sql.Result, error) {
	var link any
	if snapshot.Link != "" {
		link = snapshot.Link
	}
	args := []any{
		sql.Named("item_id", snapshot.ItemID),
		sql.Named("feed_id", snapshot.FeedID),
		sql.Named("link", link),
		sql.Named("title", snapshot.Title),
		sql.Named("content", snapshot.Content),
		sql.Named("pub_date", snapshot.PubDate),
		sql.Named("feed_name", snapshot.FeedName),
	}
	if ignoreExisting {
		return execer.Exec(`
			INSERT INTO bookmarks (item_id, feed_id, link, title, content, pub_date, feed_name)
			SELECT :item_id, :feed_id, :link, :title, :content, :pub_date, :feed_name
			WHERE NOT EXISTS (
				SELECT 1 FROM bookmarks b
				WHERE (:item_id IS NOT NULL AND b.item_id = :item_id)
				   OR (:link IS NOT NULL AND b.link = :link)
			)
			ON CONFLICT(link) DO NOTHING
		`, args...)
	}
	return execer.Exec(`
		INSERT INTO bookmarks (item_id, feed_id, link, title, content, pub_date, feed_name)
		VALUES (:item_id, :feed_id, :link, :title, :content, :pub_date, :feed_name)
	`, args...)
}

// CreateBookmark saves a snapshot of content. itemID/feedID may be nil if the
// original item/feed is gone, in which case the bookmark preserves the content.
func (s *Store) CreateBookmark(itemID *int64, feedID *int64, link, title, content string, pubDate int64, feedName string) (*model.Bookmark, error) {
	// One item has at most one bookmark even when its link is empty, because
	// NULL links cannot rely on the UNIQUE constraint to reject duplicates.
	if itemID != nil {
		existing, err := s.FindBookmarkForItem(itemID, "")
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}

	result, err := insertBookmarkSnapshot(s.db, bookmarkSnapshot{
		ItemID:   itemID,
		FeedID:   feedID,
		Link:     link,
		Title:    title,
		Content:  content,
		PubDate:  pubDate,
		FeedName: feedName,
	}, false)
	if err != nil {
		return nil, mapUniqueViolation(err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	return s.GetBookmark(id)
}

func (s *Store) DeleteBookmark(id int64) error {
	result, err := s.db.Exec(`DELETE FROM bookmarks WHERE id = :id`, sql.Named("id", id))
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("%w: bookmark", ErrNotFound)
	}
	return nil
}

// DeleteBookmarkForItem removes every bookmark that belongs to the item under
// the identity rule, so unstarring either of two same-link items clears the
// shared bookmark while an empty link only matches by item_id.
func (s *Store) DeleteBookmarkForItem(itemID int64, link string) error {
	if link == "" {
		_, err := s.db.Exec(`DELETE FROM bookmarks WHERE item_id = :item_id`, sql.Named("item_id", itemID))
		return err
	}
	_, err := s.db.Exec(`
		DELETE FROM bookmarks
		WHERE item_id = :item_id OR link = :link
	`, sql.Named("item_id", itemID), sql.Named("link", link))
	return err
}

func (s *Store) UpdateBookmarkItemIDByLink(itemID int64, link string) error {
	if link == "" {
		return nil
	}
	_, err := s.db.Exec(`
		UPDATE bookmarks
		SET item_id = :item_id
		WHERE link = :link
	`, sql.Named("item_id", itemID), sql.Named("link", link))
	return err
}

func (s *Store) CountBookmarks(params ListBookmarksParams) (int, error) {
	query := `SELECT COUNT(*) FROM bookmarks b`
	args := []any{}

	if params.GroupID != nil {
		query += ` INNER JOIN feeds ON feeds.id = b.feed_id`
	}

	query += ` WHERE 1=1`

	if params.FeedID != nil {
		query += ` AND b.feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *params.FeedID))
	}
	if params.GroupID != nil {
		query += ` AND feeds.group_id = :group_id`
		args = append(args, sql.Named("group_id", *params.GroupID))
	}

	var count int
	err := s.db.QueryRow(query, args...).Scan(&count)
	return count, err
}

func (s *Store) ListSavedItemIDs() ([]int64, error) {
	rows, err := s.db.Query(`
		SELECT item_id
		FROM bookmarks
		WHERE item_id IS NOT NULL
		ORDER BY item_id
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
