package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/0x2E/fusion/internal/filter"
	"github.com/0x2E/fusion/internal/model"
)

const filterRuleSelectColumns = `id, feed_id, group_id, mode, pattern, action, created_at, updated_at`

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// scanFilterRule reads filterRuleSelectColumns and normalizes the nullable
// scope ids.
func scanFilterRule(row rowScanner) (*model.FilterRule, error) {
	rule := &model.FilterRule{}
	var feedID, groupID sql.NullInt64
	err := row.Scan(
		&rule.ID,
		&feedID,
		&groupID,
		&rule.Mode,
		&rule.Pattern,
		&rule.Action,
		&rule.CreatedAt,
		&rule.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if feedID.Valid {
		rule.FeedID = &feedID.Int64
	}
	if groupID.Valid {
		rule.GroupID = &groupID.Int64
	}
	return rule, nil
}

func (s *Store) ListFilterRules() ([]*model.FilterRule, error) {
	rows, err := s.db.Query(`
		SELECT ` + filterRuleSelectColumns + `
		FROM filter_rules
		ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rules := []*model.FilterRule{}
	for rows.Next() {
		rule, err := scanFilterRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func (s *Store) GetFilterRule(id int64) (*model.FilterRule, error) {
	return getFilterRuleRow(s.db, id)
}

func getFilterRuleRow(queryer rowQuerier, id int64) (*model.FilterRule, error) {
	rule, err := scanFilterRule(queryer.QueryRow(`
		SELECT `+filterRuleSelectColumns+`
		FROM filter_rules
		WHERE id = :id
	`, sql.Named("id", id)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: filter rule", ErrNotFound)
		}
		return nil, fmt.Errorf("get filter rule: %w", err)
	}
	return rule, nil
}

func (s *Store) CreateFilterRule(feedID, groupID *int64, mode, pattern, action string) (*model.FilterRule, error) {
	result, err := s.db.Exec(`
		INSERT INTO filter_rules (feed_id, group_id, mode, pattern, action)
		VALUES (:feed_id, :group_id, :mode, :pattern, :action)
	`, sql.Named("feed_id", feedID), sql.Named("group_id", groupID), sql.Named("mode", mode),
		sql.Named("pattern", pattern), sql.Named("action", action))
	if err != nil {
		return nil, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	return s.GetFilterRule(id)
}

// UpdateFilterRule replaces every mutable field of a rule. If the stored rule
// was a drop rule, the conditional-request validators of every feed in its old
// scope are cleared in the same transaction: articles it dropped may still be
// in the feed, and only a full body fetch will re-evaluate them.
func (s *Store) UpdateFilterRule(id int64, feedID, groupID *int64, mode, pattern, action string) (*model.FilterRule, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	old, err := getFilterRuleRow(tx, id)
	if err != nil {
		return nil, err
	}

	result, err := tx.Exec(`
		UPDATE filter_rules
		SET feed_id = :feed_id, group_id = :group_id, mode = :mode, pattern = :pattern,
		    action = :action, updated_at = unixepoch()
		WHERE id = :id
	`, sql.Named("feed_id", feedID), sql.Named("group_id", groupID), sql.Named("mode", mode),
		sql.Named("pattern", pattern), sql.Named("action", action), sql.Named("id", id))
	if err != nil {
		return nil, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return nil, fmt.Errorf("%w: filter rule", ErrNotFound)
	}

	if old.Action == filter.ActionDrop {
		if err := clearFeedValidatorsInRuleScope(tx, old.FeedID, old.GroupID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return s.GetFilterRule(id)
}

// DeleteFilterRule removes a rule. Deleting a drop rule clears the
// conditional-request validators of every feed in its scope in the same
// transaction, so the next refresh fetches the full body and checks the
// articles the rule had dropped.
func (s *Store) DeleteFilterRule(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	old, err := getFilterRuleRow(tx, id)
	if err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM filter_rules WHERE id = :id`, sql.Named("id", id)); err != nil {
		return err
	}

	if old.Action == filter.ActionDrop {
		if err := clearFeedValidatorsInRuleScope(tx, old.FeedID, old.GroupID); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// clearFeedValidatorsInRuleScope clears only the validators, leaving the rest
// of the fetch state (notably next_check_at) untouched so the next scheduled
// refresh stays on its normal cadence.
func clearFeedValidatorsInRuleScope(tx *sql.Tx, feedID, groupID *int64) error {
	query := `UPDATE feed_fetch_state SET etag = '', last_modified = ''`
	args := []any{}
	switch {
	case feedID != nil:
		query += ` WHERE feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *feedID))
	case groupID != nil:
		query += ` WHERE feed_id IN (SELECT id FROM feeds WHERE group_id = :group_id)`
		args = append(args, sql.Named("group_id", *groupID))
	}

	_, err := tx.Exec(query, args...)
	return err
}

// FilterScopeItem is the trimmed item projection used by rule preview and
// apply. Content and link are deliberately absent: matching only ever looks at
// the title, and the apply queries fill the bookmark snapshot in SQL.
type FilterScopeItem struct {
	ID         int64
	FeedID     int64
	Title      string
	PubDate    int64
	Unread     bool
	Bookmarked bool
}

// ForEachFilterScopeItem streams every stored item in a rule's scope (read
// and unread), calling visit in preview order: most recent first. Both ids nil
// means all feeds. The callback runs while the rows are open, so callers must
// not start another query on the same connection from inside it; returning an
// error stops the scan and closes the rows.
//
// An item counts as bookmarked when a bookmark points at it or already carries
// its unique link: apply would skip either one (the link conflict is ignored),
// so the preview's "would change" count has to skip it too.
func (s *Store) ForEachFilterScopeItem(feedID, groupID *int64, visit func(*FilterScopeItem) error) error {
	query := `
		SELECT i.id, i.feed_id, i.title, i.pub_date, i.unread,
		       EXISTS(
		           SELECT 1 FROM bookmarks b
		           WHERE b.item_id = i.id OR b.link = i.link
		       ) AS bookmarked
		FROM items i
		WHERE 1=1
	`
	args := []any{}
	if feedID != nil {
		query += ` AND i.feed_id = :feed_id`
		args = append(args, sql.Named("feed_id", *feedID))
	}
	if groupID != nil {
		query += ` AND i.feed_id IN (SELECT id FROM feeds WHERE group_id = :group_id)`
		args = append(args, sql.Named("group_id", *groupID))
	}
	query += ` ORDER BY i.pub_date DESC, i.id DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		item := &FilterScopeItem{}
		var unread, bookmarked int
		if err := rows.Scan(&item.ID, &item.FeedID, &item.Title, &item.PubDate, &unread, &bookmarked); err != nil {
			return err
		}
		item.Unread = intToBool(unread)
		item.Bookmarked = intToBool(bookmarked)
		if err := visit(item); err != nil {
			return err
		}
	}
	return rows.Err()
}

const filterApplyChunkSize = 500

// ApplyFilterRuleRead marks the given items as read inside one transaction and
// returns how many rows actually changed. Already-read items are not counted,
// so the result matches the preview's "would be changed" number.
func (s *Store) ApplyFilterRuleRead(ids []int64) (int64, error) {
	return s.applyFilterInChunks(ids, func(tx *sql.Tx, chunkIDs []int64) (int64, error) {
		placeholders, args := namedIDArgs("id", chunkIDs)
		result, err := tx.Exec(fmt.Sprintf(`
			UPDATE items
			SET unread = 0
			WHERE unread = 1 AND id IN (%s)
		`, strings.Join(placeholders, ",")), args...)
		if err != nil {
			return 0, err
		}
		return result.RowsAffected()
	})
}

// ApplyFilterRuleBookmark snapshots the given items as bookmarks inside one
// transaction and returns how many bookmarks were created. Items already
// bookmarked by item_id are skipped, and a bookmark carrying the same unique
// link is ignored rather than failing the apply.
func (s *Store) ApplyFilterRuleBookmark(ids []int64) (int64, error) {
	return s.applyFilterInChunks(ids, func(tx *sql.Tx, chunkIDs []int64) (int64, error) {
		snapshots, err := listBookmarkSnapshots(tx, chunkIDs)
		if err != nil {
			return 0, err
		}

		var changed int64
		for _, snapshot := range snapshots {
			result, err := insertBookmarkSnapshot(tx, snapshot, true)
			if err != nil {
				return 0, err
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return 0, err
			}
			changed += affected
		}
		return changed, nil
	})
}

// applyFilterInChunks runs one apply callback per bounded id chunk inside a
// single transaction and sums the changed counts.
func (s *Store) applyFilterInChunks(ids []int64, applyChunk func(tx *sql.Tx, chunkIDs []int64) (int64, error)) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var changed int64
	for start := 0; start < len(ids); start += filterApplyChunkSize {
		end := min(start+filterApplyChunkSize, len(ids))
		chunkChanged, err := applyChunk(tx, ids[start:end])
		if err != nil {
			return 0, err
		}
		changed += chunkChanged
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return changed, nil
}

// listBookmarkSnapshots reads the snapshot values for items not yet bookmarked
// by item_id. Link conflicts are left to the insert's ON CONFLICT clause.
func listBookmarkSnapshots(tx *sql.Tx, ids []int64) ([]bookmarkSnapshot, error) {
	placeholders, args := namedIDArgs("id", ids)
	rows, err := tx.Query(fmt.Sprintf(`
		SELECT i.id, i.feed_id, i.link, i.title, i.content, i.pub_date, f.name
		FROM items i
		INNER JOIN feeds f ON f.id = i.feed_id
		WHERE i.id IN (%s)
		  AND NOT EXISTS (SELECT 1 FROM bookmarks b WHERE b.item_id = i.id)
		ORDER BY i.id
	`, strings.Join(placeholders, ",")), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	snapshots := []bookmarkSnapshot{}
	for rows.Next() {
		var snapshot bookmarkSnapshot
		var itemID, feedID int64
		if err := rows.Scan(&itemID, &feedID, &snapshot.Link, &snapshot.Title, &snapshot.Content, &snapshot.PubDate, &snapshot.FeedName); err != nil {
			return nil, err
		}
		snapshot.ItemID = &itemID
		snapshot.FeedID = &feedID
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, rows.Err()
}

func namedIDArgs(prefix string, ids []int64) ([]string, []any) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		name := fmt.Sprintf("%s%d", prefix, i)
		placeholders[i] = ":" + name
		args[i] = sql.Named(name, id)
	}
	return placeholders, args
}
