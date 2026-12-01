package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// AdminPost is a row including what the public read paths hide.
type AdminPost struct {
	Post
	Did     string
	Deleted bool
}

// DayCount is one bar of the per-day histogram.
type DayCount struct {
	Day   string `json:"day"`
	Posts int    `json:"n"`
}

// TopPost is one entry of the "most liked" list.
type TopPost struct {
	ID      int64
	Likes   int
	Excerpt string
}

// Stats is everything the admin dashboard asks for, already aggregated.
type Stats struct {
	Total, Live, Deleted int
	Last24h, Last7d      int
	ByDay                []DayCount
	Top                  []TopPost
	LikeBucket           [4]int // likes 0, 1, 2, 3+
	LangZh, LangEn       int
	FeedbackTotal        int
	FeedbackLast7d       int
	LikesRows            int
}

// DeletedFilter is the admin ?deleted= parameter.
type DeletedFilter string

const (
	DeletedAny  DeletedFilter = "any"
	DeletedOnly DeletedFilter = "only"
	DeletedNo   DeletedFilter = "no"
)

// AdminList returns rows including soft-deleted ones, plus the total count that
// matches the same filter (the operator tool can afford two queries).
func (s *Store) AdminList(ctx context.Context, q string, limit, offset int, filter DeletedFilter) ([]AdminPost, int, error) {
	var where []string
	var args []any

	switch filter {
	case DeletedOnly:
		where = append(where, "deleted = 1")
	case DeletedNo:
		where = append(where, "deleted = 0")
	}
	if q != "" {
		where = append(where, `(lower(body) LIKE lower(?) ESCAPE '\' OR lower(nick) LIKE lower(?) ESCAPE '\')`)
		args = append(args, "%"+q+"%", "%"+q+"%")
	}

	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM posts`+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("admin list count: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT `+postColumns+`, did, deleted FROM posts`+clause+`
		 ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("admin list: %w", err)
	}
	defer rows.Close()

	var out []AdminPost
	for rows.Next() {
		var p AdminPost
		var nick sql.NullString
		var deleted int
		if err := rows.Scan(&p.ID, &p.Body, &nick, &p.Lang, &p.Likes, &p.CreatedAt, &p.Did, &deleted); err != nil {
			return nil, 0, fmt.Errorf("admin list scan: %w", err)
		}
		p.Nick = nick.String
		p.Deleted = deleted == 1
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// AdminInsert creates a row directly, with a did no client can produce.
func (s *Store) AdminInsert(ctx context.Context, body, nick, lang string, likes int, createdAt int64) (int64, error) {
	var id int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var nickArg any
		if nick != "" {
			nickArg = nick
		}
		if lang != "zh" && lang != "en" {
			lang = "en"
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO posts(body, nick, did, lang, likes, created_at) VALUES(?,?,?,?,?,?)`,
			body, nickArg, "admin", lang, likes, createdAt)
		if err != nil {
			return fmt.Errorf("admin insert: %w", err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// AdminPatch is a partial update: nil means "leave alone".
type AdminPatch struct {
	Body    *string
	Nick    *string
	Likes   *int
	Deleted *bool
}

// AdminUpdate applies a partial update.
func (s *Store) AdminUpdate(ctx context.Context, id int64, p AdminPatch) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return s.adminUpdate(ctx, tx, id, p)
	})
}

// AdminUpdateBody is a convenience for handlers that only touch text.
func (s *Store) adminUpdate(ctx context.Context, tx *sql.Tx, id int64, p AdminPatch) error {
	sets := make([]string, 0, 4)
	args := make([]any, 0, 5)

	if p.Body != nil {
		sets = append(sets, "body = ?")
		args = append(args, *p.Body)
	}
	if p.Nick != nil {
		sets = append(sets, "nick = ?")
		if *p.Nick == "" {
			args = append(args, nil)
		} else {
			args = append(args, *p.Nick)
		}
	}

	if p.Deleted != nil {
		sets = append(sets, "deleted = ?")
		if *p.Deleted {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	// likes is derived, never assigned: adjust the synthetic log rows so the
	// invariant survives the next boot's reconciliation. Lowering below the
	// number of real likes is not possible — those rows belong to devices.
	if p.Likes != nil {
		if err := setLikesTarget(ctx, tx, id, *p.Likes); err != nil {
			return err
		}
	}

	if len(sets) == 0 {
		return nil
	}

	args = append(args, id)
	res, err := tx.ExecContext(ctx, `UPDATE posts SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return fmt.Errorf("admin update: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("admin update rows: %w", err)
	}
	if n == 0 {
		// Zero rows can also mean "no change"; check existence to be sure.
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM posts WHERE id = ?`, id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("admin update lookup: %w", err)
		}
	}
	return nil
}

// adminAdjPrefix marks like rows an operator asked for.
const adminAdjPrefix = "adj:"

// setLikesTarget moves the counter towards target by rewriting only the
// synthetic rows, then re-derives the counter itself.
func setLikesTarget(ctx context.Context, tx *sql.Tx, id int64, target int) error {
	if target < 0 {
		target = 0
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM likes WHERE post_id = ? AND did LIKE '`+adminAdjPrefix+`%'`, id); err != nil {
		return fmt.Errorf("admin likes: clear: %w", err)
	}

	var real int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM likes WHERE post_id = ?`, id).Scan(&real); err != nil {
		return fmt.Errorf("admin likes: count: %w", err)
	}

	for i := real; i < target; i++ {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO likes(post_id, did, at) VALUES(?,?,unixepoch())`,
			id, adminAdjPrefix+strconv.Itoa(i)); err != nil {
			return fmt.Errorf("admin likes: insert: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE posts SET likes = (SELECT COUNT(*) FROM likes WHERE post_id = ?) WHERE id = ?`,
		id, id); err != nil {
		return fmt.Errorf("admin likes: counter: %w", err)
	}
	return nil
}

// AdminHardDelete removes the row and its like log. No FK cascade: FKs are off
// on purpose (DESIGN §6.3), so this is explicit.
func (s *Store) AdminHardDelete(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("admin delete: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("admin delete rows: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM likes WHERE post_id = ?`, id); err != nil {
			return fmt.Errorf("admin delete likes: %w", err)
		}
		return nil
	})
}

// AdminFeedback returns private messages, newest first.
func (s *Store) AdminFeedback(ctx context.Context, limit, offset int) ([]Feedback, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM feedback`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("admin feedback count: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, body, contact, created_at FROM feedback ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("admin feedback: %w", err)
	}
	defer rows.Close()

	var out []Feedback
	for rows.Next() {
		var f Feedback
		var contact sql.NullString
		if err := rows.Scan(&f.ID, &f.Body, &contact, &f.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("admin feedback scan: %w", err)
		}
		f.Contact = contact.String
		out = append(out, f)
	}
	return out, total, rows.Err()
}

// Stats aggregates the dashboard. tzOffset is the DISPLAY_TZ offset in seconds
// at "now", applied so day buckets line up with what the site shows.
func (s *Store) Stats(ctx context.Context, now int64, tzOffset int) (Stats, error) {
	var st Stats
	cut24h, cut7d := now-86400, now-7*86400

	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(deleted = 0), 0),
		       COALESCE(SUM(deleted = 1), 0),
		       COALESCE(SUM(created_at >= ?1), 0),
		       COALESCE(SUM(created_at >= ?2), 0)
		FROM posts`, cut24h, cut7d).
		Scan(&st.Total, &st.Live, &st.Deleted, &st.Last24h, &st.Last7d)
	if err != nil {
		return st, fmt.Errorf("stats posts: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT strftime('%Y-%m-%d', created_at + ?1, 'unixepoch') AS day, COUNT(*)
		FROM posts
		WHERE deleted = 0 AND created_at >= ?2
		GROUP BY day ORDER BY day`, tzOffset, now-30*86400)
	if err != nil {
		return st, fmt.Errorf("stats by day: %w", err)
	}
	for rows.Next() {
		var d DayCount
		if err := rows.Scan(&d.Day, &d.Posts); err != nil {
			rows.Close()
			return st, fmt.Errorf("stats by day scan: %w", err)
		}
		st.ByDay = append(st.ByDay, d)
	}
	rows.Close()

	rows, err = s.db.QueryContext(ctx, `
		SELECT id, likes, substr(body, 1, 80)
		FROM posts WHERE deleted = 0
		ORDER BY likes DESC, created_at DESC LIMIT 5`)
	if err != nil {
		return st, fmt.Errorf("stats top: %w", err)
	}
	for rows.Next() {
		var t TopPost
		if err := rows.Scan(&t.ID, &t.Likes, &t.Excerpt); err != nil {
			rows.Close()
			return st, fmt.Errorf("stats top scan: %w", err)
		}
		st.Top = append(st.Top, t)
	}
	rows.Close()

	if err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(likes = 0), 0), COALESCE(SUM(likes = 1), 0),
		       COALESCE(SUM(likes = 2), 0), COALESCE(SUM(likes >= 3), 0)
		FROM posts WHERE deleted = 0`).
		Scan(&st.LikeBucket[0], &st.LikeBucket[1], &st.LikeBucket[2], &st.LikeBucket[3]); err != nil {
		return st, fmt.Errorf("stats likes: %w", err)
	}

	if err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(lang = 'zh'), 0), COALESCE(SUM(lang = 'en'), 0)
		FROM posts WHERE deleted = 0`).Scan(&st.LangZh, &st.LangEn); err != nil {
		return st, fmt.Errorf("stats lang: %w", err)
	}

	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(created_at >= ?), 0) FROM feedback`, cut7d).
		Scan(&st.FeedbackTotal, &st.FeedbackLast7d); err != nil {
		return st, fmt.Errorf("stats feedback: %w", err)
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes`).Scan(&st.LikesRows); err != nil {
		return st, fmt.Errorf("stats likes rows: %w", err)
	}

	return st, nil
}
