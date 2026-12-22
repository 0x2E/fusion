// Package store provides data access layer for Fusion RSS reader.
//
// All timestamps are stored as Unix epoch seconds (INTEGER in SQLite).
// Boolean fields are stored as INTEGER (0/1) and converted to/from Go bool.
// Named SQL parameters (:param_name) are used throughout for safety.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

var sqliteHookOnce sync.Once

func New(dbPath string) (*Store, error) {
	sqliteHookOnce.Do(func() {
		sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
			ctx := context.Background()
			if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON", nil); err != nil {
				return fmt.Errorf("enable foreign_keys: %w", err)
			}
			if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 5000", nil); err != nil {
				return fmt.Errorf("set busy_timeout: %w", err)
			}
			if _, err := conn.ExecContext(ctx, "PRAGMA journal_mode = WAL", nil); err != nil {
				return fmt.Errorf("set journal_mode: %w", err)
			}
			return nil
		})
	})

	if err := prepareLegacyDatabase(dbPath); err != nil {
		return nil, fmt.Errorf("prepare legacy database: %w", err)
	}

	db, err := sql.Open("sqlite", sqliteDSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	return s, nil
}

// sqliteDSN opens dbPath as a file: URI with immediate transactions. Deferred
// transactions that do a read before their first write (schema initialization
// on a fresh connection, or a SELECT before an INSERT) must upgrade a read
// snapshot to a writer; SQLite rejects that upgrade immediately with
// SQLITE_BUSY instead of waiting under busy_timeout. BEGIN IMMEDIATE takes the
// single writer lock up front, so concurrent writers queue under busy_timeout.
func sqliteDSN(dbPath string) string {
	u := &url.URL{Scheme: "file", RawQuery: "_txlock=immediate"}
	path := filepath.ToSlash(dbPath)
	if filepath.IsAbs(dbPath) {
		if !strings.HasPrefix(path, "/") {
			// Windows drive paths need a leading slash in a file: URI.
			path = "/" + path
		}
		u.Path = path
	} else {
		// Opaque avoids url.URL.String emitting file://name and treating a
		// relative filename as a host, while still escaping URI delimiters.
		u.Opaque = (&url.URL{Path: path}).EscapedPath()
	}
	return u.String()
}

func (s *Store) Close() error {
	return s.db.Close()
}
