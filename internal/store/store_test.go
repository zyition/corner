package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, ctx
}

func TestMigrationsApplyAndAreIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	s.Close()

	// Second boot must not re-run anything, and must not fail.
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer s2.Close()

	var n int
	if err := s2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if n != 3 {
		t.Fatalf("schema_migrations rows = %d, want 3", n)
	}

	var mode string
	if err := s2.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}

func TestSeedIsLoaded(t *testing.T) {
	s, ctx := newTestStore(t)
	n, err := s.CountLive(ctx)
	if err != nil {
		t.Fatalf("CountLive: %v", err)
	}
	if n != 26 {
		t.Fatalf("seeded live posts = %d, want 26", n)
	}

	// Seed rows must be unreachable by a real client: the did validator only
	// accepts 36-char UUIDs (SPEC §Identity).
	var weird int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM posts WHERE did NOT LIKE 'seed:%'`).Scan(&weird); err != nil {
		t.Fatalf("count non-seed: %v", err)
	}
	if weird != 0 {
		t.Fatalf("non-seed rows = %d, want 0", weird)
	}
}

func TestHomePageOrdering(t *testing.T) {
	s, ctx := newTestStore(t)

	// Wipe the seed so the fixture is the only thing in the table.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM posts`); err != nil {
		t.Fatalf("clear: %v", err)
	}

	const now = int64(1_700_000_000)
	cut24h := now - 86400
	cut7d := now - 7*86400

	insert := func(body string, likes int, createdAt int64, deleted int) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO posts(body, nick, did, lang, likes, deleted, created_at)
			 VALUES(?, NULL, ?, 'en', ?, ?, ?)`,
			body, "11111111-1111-1111-1111-111111111111", likes, deleted, createdAt,
		); err != nil {
			t.Fatalf("insert %s: %v", body, err)
		}
	}

	insert("old-none", 0, now-10*86400, 0)  // 0
	insert("fresh", 0, now-3600, 0)         // 10
	insert("liked-old", 1, now-10*86400, 0) // 20
	insert("week", 0, now-3*86400, 0)       // 5
	insert("gone", 99, now, 1)              // deleted: must never appear

	got, err := s.HomePage(ctx, cut24h, cut7d, 10, 0)
	if err != nil {
		t.Fatalf("HomePage: %v", err)
	}
	want := []string{"liked-old", "fresh", "week", "old-none"}
	if len(got) != len(want) {
		t.Fatalf("got %d posts, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Body != want[i] {
			t.Fatalf("position %d = %q, want %q", i, got[i].Body, want[i])
		}
	}

	// Offset/limit must slice the same ordering, which is what the rotation
	// relies on.
	tail, err := s.HomePage(ctx, cut24h, cut7d, 2, 2)
	if err != nil {
		t.Fatalf("HomePage offset: %v", err)
	}
	if len(tail) != 2 || tail[0].Body != "week" || tail[1].Body != "old-none" {
		t.Fatalf("offset page = %v, want [week old-none]", bodies(tail))
	}
}

func TestGetLive(t *testing.T) {
	s, ctx := newTestStore(t)

	p, err := s.HomePage(ctx, 0, 0, 1, 0)
	if err != nil || len(p) != 1 {
		t.Fatalf("HomePage: %v %v", p, err)
	}

	got, err := s.GetLive(ctx, p[0].ID)
	if err != nil {
		t.Fatalf("GetLive: %v", err)
	}
	if got.ID != p[0].ID {
		t.Fatalf("GetLive id = %d, want %d", got.ID, p[0].ID)
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE posts SET deleted = 1 WHERE id = ?`, p[0].ID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	if _, err := s.GetLive(ctx, p[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetLive on deleted = %v, want ErrNotFound", err)
	}
}

func TestPing(t *testing.T) {
	s, ctx := newTestStore(t)
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func bodies(ps []Post) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Body
	}
	return out
}
