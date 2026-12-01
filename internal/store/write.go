package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNotOwner is returned when the row exists but belongs to another device.
var ErrNotOwner = errors.New("store: not owner")

// InsertPost stores one sentence and returns its internal id.
func (s *Store) InsertPost(ctx context.Context, body, nick, did, lang string, now int64) (int64, error) {
	var id int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var nickArg any
		if nick != "" {
			nickArg = nick
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO posts(body, nick, did, lang, created_at) VALUES(?,?,?,?,?)`,
			body, nickArg, did, lang, now)
		if err != nil {
			return fmt.Errorf("insert post: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("insert post id: %w", err)
		}
		return nil
	})
	return id, err
}

// Like records a like if this device has not already left one, and returns the
// authoritative count. Idempotent by (post_id, did): a double click and a
// retried request are indistinguishable from success.
func (s *Store) Like(ctx context.Context, postID int64, did string, now int64) (int, error) {
	return s.mutateLike(ctx, postID, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx,
			`INSERT INTO likes(post_id, did, at) VALUES(?,?,?) ON CONFLICT DO NOTHING`,
			postID, did, now)
	}, +1)
}

// Unlike removes a like if it exists. A no-op when it does not, never an error:
// the client is toggling and an error would leave the UI stuck.
func (s *Store) Unlike(ctx context.Context, postID int64, did string) (int, error) {
	return s.mutateLike(ctx, postID, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `DELETE FROM likes WHERE post_id = ? AND did = ?`, postID, did)
	}, -1)
}

func (s *Store) mutateLike(ctx context.Context, postID int64, change func(*sql.Tx) (sql.Result, error), delta int) (int, error) {
	var likes int
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM posts WHERE id = ? AND deleted = 0`, postID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("like: lookup post: %w", err)
		}

		res, err := change(tx)
		if err != nil {
			return fmt.Errorf("like: apply: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("like: rows affected: %w", err)
		}
		if affected == 1 {
			// posts.likes is the authoritative counter; the likes table is the
			// idempotency log. Both move in the same transaction.
			if delta > 0 {
				_, err = tx.ExecContext(ctx, `UPDATE posts SET likes = likes + 1 WHERE id = ?`, postID)
			} else {
				_, err = tx.ExecContext(ctx, `UPDATE posts SET likes = MAX(likes - 1, 0) WHERE id = ?`, postID)
			}
			if err != nil {
				return fmt.Errorf("like: counter: %w", err)
			}
		}

		if err := tx.QueryRowContext(ctx, `SELECT likes FROM posts WHERE id = ?`, postID).Scan(&likes); err != nil {
			return fmt.Errorf("like: read counter: %w", err)
		}
		return nil
	})
	return likes, err
}

// SoftDelete marks a post deleted, but only for the device that wrote it.
// Missing and already-deleted collapse to ErrNotFound on purpose.
func (s *Store) SoftDelete(ctx context.Context, postID int64, did string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var owner string
		var deleted bool
		err := tx.QueryRowContext(ctx, `SELECT did, deleted FROM posts WHERE id = ?`, postID).Scan(&owner, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("delete: lookup: %w", err)
		}
		if owner != did {
			return ErrNotOwner
		}
		if deleted {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `UPDATE posts SET deleted = 1 WHERE id = ?`, postID); err != nil {
			return fmt.Errorf("delete: %w", err)
		}
		return nil
	})
}

// InsertFeedback stores a private message.
func (s *Store) InsertFeedback(ctx context.Context, body, contact string, now int64) (int64, error) {
	var id int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var contactArg any
		if contact != "" {
			contactArg = contact
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO feedback(body, contact, created_at) VALUES(?,?,?)`, body, contactArg, now)
		if err != nil {
			return fmt.Errorf("insert feedback: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("insert feedback id: %w", err)
		}
		return nil
	})
	return id, err
}
