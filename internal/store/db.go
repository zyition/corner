// Package store is the only package that speaks SQL.
//
// Everything it returns is already filtered and typed; nothing above it
// constructs a query. See DESIGN §6.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, registered as "sqlite"
	sqlite3 "modernc.org/sqlite"
)

// ErrNotFound is returned for a missing or soft-deleted row. Callers must not
// distinguish the two: the difference would be an oracle for probing ids.
var ErrNotFound = errors.New("store: not found")

// Store owns the database handle. It is safe for concurrent use.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path and runs migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("store: create db directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}

	// WAL: many readers, one writer. Four connections is plenty for this site
	// and keeps the per-connection page cache bounded (DESIGN §6.2).
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)

	s := &Store{db: db}

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// dsn builds the connection string. Pragmas are applied by the driver on every
// new connection, so a pooled reconnect cannot silently lose WAL or the busy
// timeout. _txlock=immediate makes BeginTx take the write lock up front, which
// is what lets busy_timeout do its job instead of failing on a lock upgrade.
func dsn(path string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(0)")   // no FKs by design: soft deletes, admin hard deletes
	q.Add("_pragma", "cache_size(-4000)") // 4 MiB page cache, per connection
	q.Add("_pragma", "temp_store(file)")  // keep heap flat on a 1 GB box
	q.Add("_pragma", "mmap_size(0)")
	q.Set("_txlock", "immediate")
	return "file:" + path + "?" + q.Encode()
}

// Close flushes and releases the handle.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	// Cheap housekeeping; the result does not matter on the way out.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = s.db.ExecContext(ctx, "PRAGMA optimize")
	return s.db.Close()
}

// Ping reports whether the database answers. Used by /healthz.
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// tx runs fn inside a write transaction, retrying the two "someone else has the
// lock" cases a few times before giving up.
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	const attempts = 3
	var err error
	for i := 0; i < attempts; i++ {
		err = s.txOnce(ctx, fn)
		if err == nil || !isBusy(err) {
			return err
		}
		if i == attempts-1 {
			break
		}
		// 5–50 ms jittered backoff, without a dependency on math/rand's global
		// state: i*17 is enough spread for three attempts.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(5+i*17) * time.Millisecond):
		}
	}
	return err
}

func (s *Store) txOnce(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// isBusy reports SQLITE_BUSY / SQLITE_LOCKED, the only retryable failures.
func isBusy(err error) bool {
	var se *sqlite3.Error
	if errors.As(err, &se) {
		switch se.Code() {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return true
		}
		return false
	}
	// Fallback for wrapped/string-only cases.
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "sqlite_busy")
}

// Probe checks the database from outside the process, for `corner
// -healthcheck`. It opens read-only, runs the cheapest possible query against
// real data, and closes. Nothing is migrated and nothing is created: a health
// probe must not change state.
func Probe(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&"+url.Values{
		"_pragma": []string{"busy_timeout(2000)"},
	}.Encode())
	if err != nil {
		return fmt.Errorf("store: probe open: %w", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM posts`).Scan(&n); err != nil {
		return fmt.Errorf("store: probe query: %w", err)
	}
	return nil
}
