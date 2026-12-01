package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

const testDid = "123e4567-e89b-42d3-a456-426614174000"

func TestInsertPost(t *testing.T) {
	s, ctx := newTestStore(t)
	id, err := s.InsertPost(ctx, "hello", "", testDid, "en", 1_700_000_000)
	if err != nil {
		t.Fatalf("InsertPost: %v", err)
	}
	p, err := s.GetLive(ctx, id)
	if err != nil {
		t.Fatalf("GetLive: %v", err)
	}
	if p.Body != "hello" || p.Nick != "" || p.Lang != "en" || p.Likes != 0 {
		t.Fatalf("round trip = %+v", p)
	}

	id2, err := s.InsertPost(ctx, "with nick", "小明", testDid, "zh", 1_700_000_001)
	if err != nil {
		t.Fatalf("InsertPost nick: %v", err)
	}
	p2, _ := s.GetLive(ctx, id2)
	if p2.Nick != "小明" || p2.Lang != "zh" {
		t.Fatalf("nick/lang round trip = %+v", p2)
	}
}

func TestLikeIsIdempotentAndCountsAgree(t *testing.T) {
	s, ctx := newTestStore(t)
	id, _ := s.InsertPost(ctx, "like me", "", testDid, "en", 1_700_000_000)

	n, err := s.Like(ctx, id, testDid, 1_700_000_100)
	if err != nil || n != 1 {
		t.Fatalf("Like = %d, %v", n, err)
	}
	n, err = s.Like(ctx, id, testDid, 1_700_000_101)
	if err != nil || n != 1 {
		t.Fatalf("Like twice = %d, %v (want 1)", n, err)
	}

	// A different device counts separately.
	n, err = s.Like(ctx, id, "223e4567-e89b-42d3-a456-426614174000", 1_700_000_102)
	if err != nil || n != 2 {
		t.Fatalf("Like other = %d, %v", n, err)
	}

	var rows int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes WHERE post_id = ?`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("likes rows = %d, want 2", rows)
	}
}

func TestUnlikeFloorsAtZero(t *testing.T) {
	s, ctx := newTestStore(t)
	id, _ := s.InsertPost(ctx, "unlike me", "", testDid, "en", 1_700_000_000)

	n, err := s.Unlike(ctx, id, testDid)
	if err != nil || n != 0 {
		t.Fatalf("Unlike with no like = %d, %v", n, err)
	}

	if _, err := s.Like(ctx, id, testDid, 1_700_000_100); err != nil {
		t.Fatal(err)
	}
	n, err = s.Unlike(ctx, id, testDid)
	if err != nil || n != 0 {
		t.Fatalf("Unlike = %d, %v", n, err)
	}
	n, err = s.Unlike(ctx, id, testDid)
	if err != nil || n != 0 {
		t.Fatalf("Unlike twice = %d, %v", n, err)
	}
}

func TestLikeMissingPost(t *testing.T) {
	s, ctx := newTestStore(t)
	if _, err := s.Like(ctx, 999999, testDid, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Like on missing post = %v, want ErrNotFound", err)
	}
}

func TestSoftDeleteOwnership(t *testing.T) {
	s, ctx := newTestStore(t)
	id, _ := s.InsertPost(ctx, "mine", "", testDid, "en", 1_700_000_000)

	if err := s.SoftDelete(ctx, id, "223e4567-e89b-42d3-a456-426614174000"); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("delete by stranger = %v, want ErrNotOwner", err)
	}
	if err := s.SoftDelete(ctx, 999999, testDid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing = %v, want ErrNotFound", err)
	}
	if err := s.SoftDelete(ctx, id, testDid); err != nil {
		t.Fatalf("delete own = %v", err)
	}
	if _, err := s.GetLive(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted post still readable: %v", err)
	}
	if err := s.SoftDelete(ctx, id, testDid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice = %v, want ErrNotFound", err)
	}
}

func TestConcurrentLikesKeepCounterConsistent(t *testing.T) {
	// The real test of BEGIN IMMEDIATE + busy retry: 50 devices, one row.
	s, ctx := newTestStore(t)
	id, _ := s.InsertPost(ctx, "popular", "", testDid, "en", 1_700_000_000)

	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			did := "123e4567-e89b-42d3-a456-4266141740" + string(rune('0'+i%10)) + string(rune('a'+i/10))
			if _, err := s.Like(ctx, id, did, 1); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent like: %v", err)
	}

	p, err := s.GetLive(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes WHERE post_id = ?`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if p.Likes != rows {
		t.Fatalf("counter %d != rows %d", p.Likes, rows)
	}
}

func TestInsertFeedback(t *testing.T) {
	s, ctx := newTestStore(t)
	if _, err := s.InsertFeedback(ctx, "a note", "x@y", 1_700_000_000); err != nil {
		t.Fatalf("InsertFeedback: %v", err)
	}
	var body string
	var contact *string
	if err := s.db.QueryRowContext(ctx, `SELECT body, contact FROM feedback ORDER BY id DESC LIMIT 1`).Scan(&body, &contact); err != nil {
		t.Fatal(err)
	}
	if body != "a note" || contact == nil || *contact != "x@y" {
		t.Fatalf("feedback = %q %v", body, contact)
	}
}

func TestMigrationsOnFreshFile(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "sub", "dir", "x.db"))
	if err != nil {
		t.Fatalf("Open should create the directory: %v", err)
	}
	s.Close()
}
