package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/0x2E/fusion/internal/filter"
	"github.com/0x2E/fusion/internal/model"
)

func (s *Store) ListGroups() ([]*model.Group, error) {
	rows, err := s.db.Query(`
		SELECT id, name, created_at, updated_at
		FROM groups
		ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groups := []*model.Group{}
	for rows.Next() {
		g := &model.Group{}
		if err := rows.Scan(&g.ID, &g.Name, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func (s *Store) GetGroup(id int64) (*model.Group, error) {
	g := &model.Group{}
	err := s.db.QueryRow(`
		SELECT id, name, created_at, updated_at
		FROM groups
		WHERE id = :id
	`, sql.Named("id", id)).Scan(&g.ID, &g.Name, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: group", ErrNotFound)
		}
		return nil, fmt.Errorf("get group: %w", err)
	}
	return g, nil
}

func (s *Store) GetGroupByName(name string) (*model.Group, error) {
	g := &model.Group{}
	err := s.db.QueryRow(`
		SELECT id, name, created_at, updated_at
		FROM groups
		WHERE name = :name
	`, sql.Named("name", name)).Scan(&g.ID, &g.Name, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: group", ErrNotFound)
		}
		return nil, fmt.Errorf("get group by name: %w", err)
	}
	return g, nil
}

func (s *Store) CreateGroup(name string) (*model.Group, error) {
	result, err := s.db.Exec(`
		INSERT INTO groups (name) VALUES (:name)
	`, sql.Named("name", name))
	if err != nil {
		return nil, mapUniqueViolation(err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	return s.GetGroup(id)
}

func (s *Store) UpdateGroup(id int64, name string) error {
	result, err := s.db.Exec(`
		UPDATE groups
		SET name = :name, updated_at = unixepoch()
		WHERE id = :id
	`, sql.Named("name", name), sql.Named("id", id))
	if err != nil {
		return mapUniqueViolation(err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("%w: group", ErrNotFound)
	}
	return nil
}

// DefaultGroupID is the group every feed falls back to. The initial migration
// creates it and the schema gives feeds a default group_id of 1.
const DefaultGroupID int64 = 1

// DeleteGroup removes a group and moves all its feeds to the default group.
// The default group itself cannot be deleted to ensure all feeds have a valid group.
func (s *Store) DeleteGroup(id int64) error {
	if id == DefaultGroupID {
		return fmt.Errorf("%w: cannot delete default group", ErrInvalid)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// A group-scoped drop rule disappears with the group (FK cascade). Clear
	// its feeds' validators before the move, while group membership still
	// identifies them, so the next refresh re-checks the articles it dropped.
	var hasDropRule bool
	if err := tx.QueryRow(`
		SELECT EXISTS(SELECT 1 FROM filter_rules WHERE group_id = :id AND action = :action)
	`, sql.Named("id", id), sql.Named("action", filter.ActionDrop)).Scan(&hasDropRule); err != nil {
		return err
	}
	if hasDropRule {
		if err := clearFeedValidatorsInRuleScope(tx, nil, &id); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`UPDATE feeds SET group_id = 1 WHERE group_id = :id`, sql.Named("id", id)); err != nil {
		return err
	}

	result, err := tx.Exec(`DELETE FROM groups WHERE id = :id`, sql.Named("id", id))
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("%w: group", ErrNotFound)
	}

	return tx.Commit()
}
