package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migration is one versioned, forward-only step.
type migration struct {
	version  int
	name     string
	checksum string // sha256 of the file, hex[0:16]
	sql      string
}

// migrate applies every embedded migration that is not yet recorded.
//
// There is no "down": to undo something, ship a new migration. SQLite's DDL is
// transactional, so a failure leaves the file exactly as it was (DESIGN §6.3).
func (s *Store) migrate(ctx context.Context) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}

	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			CREATE TABLE IF NOT EXISTS schema_migrations (
			  version    INTEGER PRIMARY KEY,
			  name       TEXT    NOT NULL,
			  checksum   TEXT    NOT NULL,
			  applied_at INTEGER NOT NULL
			)`); err != nil {
			return fmt.Errorf("store: create schema_migrations: %w", err)
		}

		applied := map[int]string{}
		rows, err := tx.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations`)
		if err != nil {
			return fmt.Errorf("store: read schema_migrations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var v int
			var sum string
			if err := rows.Scan(&v, &sum); err != nil {
				return fmt.Errorf("store: scan schema_migrations: %w", err)
			}
			applied[v] = sum
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("store: iterate schema_migrations: %w", err)
		}
		rows.Close()

		for _, m := range migrations {
			if sum, ok := applied[m.version]; ok {
				if sum != m.checksum {
					// Someone edited a migration that already ran here. The only
					// correct response is to stop.
					return fmt.Errorf("store: migration %04d %s: checksum mismatch (db %s, file %s)",
						m.version, m.name, sum, m.checksum)
				}
				continue
			}
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return fmt.Errorf("store: apply migration %04d %s: %w", m.version, m.name, err)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES(?,?,?,unixepoch())`,
				m.version, m.name, m.checksum,
			); err != nil {
				return fmt.Errorf("store: record migration %04d %s: %w", m.version, m.name, err)
			}
		}
		return nil
	})
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("store: read migrations dir: %w", err)
	}

	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".sql")
		prefix, rest, ok := strings.Cut(name, "_")
		if !ok {
			return nil, fmt.Errorf("store: migration %q must be NNNN_name.sql", e.Name())
		}
		version, err := strconv.Atoi(prefix)
		if err != nil {
			return nil, fmt.Errorf("store: migration %q: bad version prefix: %w", e.Name(), err)
		}
		b, err := fs.ReadFile(migrationsFS, "migrations/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("store: read migration %q: %w", e.Name(), err)
		}
		sum := sha256.Sum256(b)
		out = append(out, migration{
			version:  version,
			name:     rest,
			checksum: hex.EncodeToString(sum[:])[:16],
			sql:      string(b),
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i := 1; i < len(out); i++ {
		if out[i].version == out[i-1].version {
			return nil, fmt.Errorf("store: duplicate migration version %04d", out[i].version)
		}
	}
	return out, nil
}
