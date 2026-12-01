package store

import (
	"context"
	"fmt"
)

// ReconcileLikes recomputes the denormalised counter from the like log.
//
// `posts.likes` exists for ORDER BY and for rendering; the `likes` table is the
// truth. Any write path keeps them in step inside one transaction, so this
// should normally touch zero rows — it is a cheap guard against the drift that
// happens anyway (a kill -9 mid-transaction cannot cause it, but a hand-edited
// row or an interrupted migration can).
//
// It runs at every boot and is idempotent: the second run always returns 0.
func (s *Store) ReconcileLikes(ctx context.Context) (int64, error) {
	const q = `
		UPDATE posts
		SET likes = (SELECT COUNT(*) FROM likes l WHERE l.post_id = posts.id)
		WHERE likes <> (SELECT COUNT(*) FROM likes l WHERE l.post_id = posts.id)`

	res, err := s.db.ExecContext(ctx, q)
	if err != nil {
		return 0, fmt.Errorf("store: reconcile likes: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: reconcile likes rows: %w", err)
	}
	return n, nil
}
