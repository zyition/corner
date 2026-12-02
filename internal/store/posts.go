package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const postColumns = `id, body, nick, lang, likes, created_at`

// CountLive returns the number of posts visible to the public. Used to clamp
// the home window when the table is small (DESIGN §7.4).
func (s *Store) CountLive(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM posts WHERE deleted = 0`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count posts: %w", err)
	}
	return n, nil
}

// HomePage returns one page of the ranked, live feed.
//
// cut24h and cut7d must be derived from the current six-hour bucket start, not
// from time.Now(): that is what makes two renders inside one bucket return
// identical rows (DESIGN §7.2). The score is integer-only so there is no float
// tie-breaking to reason about:
//
//	likes*4 + (last 24h ? 20 : last 7d ? 8 : 0)
//
// Cold-start weighting: during launch the table is mostly seed rows, and a
// like-heavy old post would otherwise bury every fresh post on home. One
// recency bump (+20) now exactly cancels a 5-like old post and beats anything
// with ≤4 likes, so new posts always get exposure while likes still reorder the
// tail. Likes influence the order; they no longer decide it.
func (s *Store) HomePage(ctx context.Context, cut24h, cut7d int64, limit, offset int) ([]Post, error) {
	const q = `
		SELECT ` + postColumns + `
		FROM posts
		WHERE deleted = 0
		ORDER BY (likes * 4
		          + CASE WHEN created_at >= ?1 THEN 20
		                 WHEN created_at >= ?2 THEN 8
		                 ELSE 0 END) DESC,
		         id DESC
		LIMIT ?3 OFFSET ?4`

	rows, err := s.db.QueryContext(ctx, q, cut24h, cut7d, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("store: home page: %w", err)
	}
	defer rows.Close()
	return scanPosts(rows)
}

// GetLive returns a post that is not deleted. Soft-deleted and missing rows are
// the same error on purpose: the difference would leak whether an id exists.
func (s *Store) GetLive(ctx context.Context, id int64) (Post, error) {
	const q = `SELECT ` + postColumns + ` FROM posts WHERE id = ? AND deleted = 0`
	p, err := scanPost(s.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, ErrNotFound
	}
	if err != nil {
		return Post{}, fmt.Errorf("store: get post: %w", err)
	}
	return p, nil
}

// rowScanner is satisfied by *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanPost(r rowScanner) (Post, error) {
	var p Post
	var nick sql.NullString
	if err := r.Scan(&p.ID, &p.Body, &nick, &p.Lang, &p.Likes, &p.CreatedAt); err != nil {
		return Post{}, err
	}
	p.Nick = nick.String
	return p, nil
}

func scanPosts(rows *sql.Rows) ([]Post, error) {
	var out []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan post: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate posts: %w", err)
	}
	return out, nil
}

// RecentPage returns live posts newest first: the /history list, and the
// fallback order behind /search (DESIGN §13.4).
//
// Callers ask for limit+1 and drop the extra row, which is how "is there a next
// page" is answered without a second COUNT over a scan.
func (s *Store) RecentPage(ctx context.Context, limit, offset int) ([]Post, error) {
	const q = `
		SELECT ` + postColumns + `
		FROM posts
		WHERE deleted = 0
		ORDER BY created_at DESC, id DESC
		LIMIT ?1 OFFSET ?2`

	rows, err := s.db.QueryContext(ctx, q, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("store: recent page: %w", err)
	}
	defer rows.Close()
	return scanPosts(rows)
}

// Search matches body or nick with a LIKE pattern the caller has already
// escaped (see text.EscapeLike). lower() makes ASCII folding explicit; CJK is
// unaffected by it, which is what we want.
func (s *Store) Search(ctx context.Context, pattern string, limit, offset int) ([]Post, error) {
	const q = `
		SELECT ` + postColumns + `
		FROM posts
		WHERE deleted = 0
		  AND (lower(body) LIKE lower(?1) ESCAPE '\'
		       OR lower(nick) LIKE lower(?1) ESCAPE '\')
		ORDER BY created_at DESC, id DESC
		LIMIT ?2 OFFSET ?3`

	rows, err := s.db.QueryContext(ctx, q, pattern, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("store: search: %w", err)
	}
	defer rows.Close()
	return scanPosts(rows)
}

// SitemapPosts returns the id and created_at of every live post, for the
// sitemap's permalink list. A deleted post's permalink is a 404 and must
// never appear, hence the same `deleted = 0` filter as every public query.
func (s *Store) SitemapPosts(ctx context.Context) ([]Post, error) {
	const q = `SELECT id, created_at FROM posts WHERE deleted = 0 ORDER BY id`

	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("store: sitemap posts: %w", err)
	}
	defer rows.Close()

	var posts []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: sitemap posts: %w", err)
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}
