package store

import "testing"

// Every row's counter must equal its like rows, right after a fresh boot: the
// migration backfills the seeded decorative counts, so there are no exceptions.
func TestCounterMatchesLikeRowsAfterOpen(t *testing.T) {
	s, ctx := newTestStore(t)

	var rows, bad int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(likes <> (SELECT COUNT(*) FROM likes l WHERE l.post_id = posts.id)), 0) FROM posts`).
		Scan(&rows, &bad); err != nil {
		t.Fatal(err)
	}
	if rows == 0 {
		t.Fatal("no posts")
	}
	if bad != 0 {
		t.Fatalf("%d of %d rows have a counter that disagrees with the like log", bad, rows)
	}

	// The seeded counts survive the backfill: the wall must not look dead.
	var seeded int
	if err := s.db.QueryRowContext(ctx, `SELECT likes FROM posts WHERE did = 'seed:0001'`).Scan(&seeded); err != nil {
		t.Fatal(err)
	}
	if seeded != 12 {
		t.Fatalf("seed:0001 likes = %d, want 12 (decorative base preserved)", seeded)
	}
}

func TestReconcileLikesRepairsDrift(t *testing.T) {
	s, ctx := newTestStore(t)
	id, err := s.InsertPost(ctx, "drifted", "", testDid, "en", 1_700_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Like(ctx, id, testDid, 1_700_000_100); err != nil {
		t.Fatal(err)
	}

	// Simulate the historical drift: a counter that no longer matches the log.
	if _, err := s.db.ExecContext(ctx, `UPDATE posts SET likes = 99 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}

	n, err := s.ReconcileLikes(ctx)
	if err != nil {
		t.Fatalf("ReconcileLikes: %v", err)
	}
	if n != 1 {
		t.Fatalf("reconciled %d rows, want 1", n)
	}

	var likes int
	if err := s.db.QueryRowContext(ctx, `SELECT likes FROM posts WHERE id = ?`, id).Scan(&likes); err != nil {
		t.Fatal(err)
	}
	if likes != 1 {
		t.Fatalf("likes = %d, want 1 (one real like)", likes)
	}

	// Idempotent: the second pass has nothing to do.
	if n, err := s.ReconcileLikes(ctx); err != nil || n != 0 {
		t.Fatalf("second reconcile = %d, %v; want 0, nil", n, err)
	}
}

func TestAdminPatchLikesKeepsInvariant(t *testing.T) {
	s, ctx := newTestStore(t)
	id, err := s.InsertPost(ctx, "operator likes", "", testDid, "en", 1_700_000_000)
	if err != nil {
		t.Fatal(err)
	}

	raise := 5
	if err := s.AdminUpdate(ctx, id, AdminPatch{Likes: &raise}); err != nil {
		t.Fatalf("AdminUpdate: %v", err)
	}
	check := func(want int) {
		t.Helper()
		var counter, rows int
		if err := s.db.QueryRowContext(ctx,
			`SELECT likes, (SELECT COUNT(*) FROM likes WHERE post_id = posts.id) FROM posts WHERE id = ?`, id).
			Scan(&counter, &rows); err != nil {
			t.Fatal(err)
		}
		if counter != want || rows != want {
			t.Fatalf("counter=%d rows=%d, want both %d", counter, rows, want)
		}
	}
	check(5)

	// Lowering is allowed as long as it stays above the real likes.
	lower := 2
	if err := s.AdminUpdate(ctx, id, AdminPatch{Likes: &lower}); err != nil {
		t.Fatal(err)
	}
	check(2)

	// A real like is a real row: the operator cannot erase it by lowering.
	if _, err := s.Like(ctx, id, "223e4567-e89b-42d3-a456-426614174000", 1_700_000_100); err != nil {
		t.Fatal(err)
	}
	zero := 0
	if err := s.AdminUpdate(ctx, id, AdminPatch{Likes: &zero}); err != nil {
		t.Fatal(err)
	}
	check(1)

	// And a reconciliation at boot must not undo any of it.
	if n, err := s.ReconcileLikes(ctx); err != nil || n != 0 {
		t.Fatalf("reconcile after admin edit = %d, %v; want 0, nil", n, err)
	}
}
