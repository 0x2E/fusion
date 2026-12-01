package store

import (
	"database/sql"
)

// GreaderItemRef is the minimal item shape the Google Reader API needs for
// stream/items/ids: an id plus the arrival time Fusion uses as the sync clock.
type GreaderItemRef struct {
	ID        int64
	CreatedAt int64
}

// ListGreaderItemRefsParams filters and pages items for the Google Reader API.
//
// FeedID, GroupID and Starred select a stream (nil = not filtered).
// UnreadOnly keeps only unread items (the client's xt=read exclusion).
// SinceCreatedAt/UntilCreatedAt bound by the item's arrival time (0 = open),
// not by pub_date: a newly fetched article with an old pub_date must still
// show up in an incremental sync.
// AfterID is the continuation cursor: only items strictly beyond it in the
// current sort direction are returned (nil = first page).
// Limit = 0 means no limit.
type ListGreaderItemRefsParams struct {
	FeedID         *int64
	GroupID        *int64
	Starred        bool
	UnreadOnly     bool
	SinceCreatedAt int64
	UntilCreatedAt int64
	AfterID        *int64
	Ascending      bool
	Limit          int
}

func (s *Store) ListGreaderItemRefs(params ListGreaderItemRefsParams) ([]GreaderItemRef, error) {
	query := `
		SELECT items.id, items.created_at
		FROM items
	`
	args := []any{}

	if params.GroupID != nil {
		query += ` INNER JOIN feeds ON items.feed_id = feeds.id`
	}
	if params.Starred {
		query += ` INNER JOIN bookmarks ON bookmarks.item_id = items.id`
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
	if params.UnreadOnly {
		query += ` AND items.unread = 1`
	}
	if params.SinceCreatedAt > 0 {
		query += ` AND items.created_at >= :since_created_at`
		args = append(args, sql.Named("since_created_at", params.SinceCreatedAt))
	}
	if params.UntilCreatedAt > 0 {
		query += ` AND items.created_at <= :until_created_at`
		args = append(args, sql.Named("until_created_at", params.UntilCreatedAt))
	}
	if params.AfterID != nil {
		if params.Ascending {
			query += ` AND items.id > :after_id`
		} else {
			query += ` AND items.id < :after_id`
		}
		args = append(args, sql.Named("after_id", *params.AfterID))
	}

	// Items are inserted in pull order, so the id is the arrival sequence.
	orderBy := "DESC"
	if params.Ascending {
		orderBy = "ASC"
	}
	query += ` ORDER BY items.id ` + orderBy

	if params.Limit > 0 {
		query += ` LIMIT :limit`
		args = append(args, sql.Named("limit", params.Limit))
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	refs := []GreaderItemRef{}
	for rows.Next() {
		ref := GreaderItemRef{}
		if err := rows.Scan(&ref.ID, &ref.CreatedAt); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}

	return refs, rows.Err()
}

// NewestItemCreatedAtPerFeed reports each feed's newest item arrival time, the
// value served as newestItemTimestampUsec by the Google Reader API.
func (s *Store) NewestItemCreatedAtPerFeed() (map[int64]int64, error) {
	rows, err := s.db.Query(`
		SELECT feed_id, MAX(created_at)
		FROM items
		GROUP BY feed_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := map[int64]int64{}
	for rows.Next() {
		var feedID int64
		var newest int64
		if err := rows.Scan(&feedID, &newest); err != nil {
			return nil, err
		}
		result[feedID] = newest
	}

	return result, rows.Err()
}

// MarkAllAsReadBeforeCreatedAt marks every item that arrived no later than
// before as read. Keyed on created_at (arrival time), the same clock the
// Google Reader API exposes as timestampUsec, so a ts cutoff sent back by a
// client marks exactly the items it has seen.
func (s *Store) MarkAllAsReadBeforeCreatedAt(before int64) error {
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE created_at <= :before
	`, sql.Named("before", before))
	return err
}

func (s *Store) MarkFeedAsReadBeforeCreatedAt(feedID, before int64) error {
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE feed_id = :feed_id
		  AND created_at <= :before
	`, sql.Named("feed_id", feedID), sql.Named("before", before))
	return err
}

func (s *Store) MarkGroupAsReadBeforeCreatedAt(groupID, before int64) error {
	_, err := s.db.Exec(`
		UPDATE items
		SET unread = 0
		WHERE feed_id IN (
			SELECT id
			FROM feeds
			WHERE group_id = :group_id
		)
		  AND created_at <= :before
	`, sql.Named("group_id", groupID), sql.Named("before", before))
	return err
}

// ListGreaderFeedCategories returns feed id -> (feed name, site url, group
// name) for building Google Reader API payloads that need origin and label
// information. A single join beats three lookups per item batch.
type GreaderFeedInfo struct {
	FeedID    int64
	Name      string
	SiteURL   string
	GroupName string
}

func (s *Store) ListGreaderFeedInfos() ([]GreaderFeedInfo, error) {
	rows, err := s.db.Query(`
		SELECT feeds.id, feeds.name, COALESCE(feeds.site_url, ''), groups.name
		FROM feeds
		INNER JOIN groups ON feeds.group_id = groups.id
		ORDER BY feeds.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	infos := []GreaderFeedInfo{}
	for rows.Next() {
		info := GreaderFeedInfo{}
		if err := rows.Scan(&info.FeedID, &info.Name, &info.SiteURL, &info.GroupName); err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}

	return infos, rows.Err()
}
