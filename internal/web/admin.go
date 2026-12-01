package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

// AdminStore is the admin surface's view of the database. Kept separate from
// Store so the public read/write paths cannot accidentally call an admin query.
type AdminStore interface {
	AdminList(ctx context.Context, q string, limit, offset int, filter store.DeletedFilter) ([]store.AdminPost, int, error)
	AdminInsert(ctx context.Context, body, nick, lang string, likes int, createdAt int64) (int64, error)
	AdminUpdate(ctx context.Context, id int64, p store.AdminPatch) error
	AdminHardDelete(ctx context.Context, id int64) error
	AdminFeedback(ctx context.Context, limit, offset int) ([]store.Feedback, int, error)
	Stats(ctx context.Context, now int64, tzOffset int) (store.Stats, error)
}

// adminRoutes registers the whole /api/admin subtree.
//
// It is not registered at all when ADMIN_TOKEN is empty: "not found" is the
// strongest possible 404, and there is no code path to reach it.
func (s *Server) adminRoutes(st AdminStore) {
	if s.cfg.AdminToken == "" {
		return
	}

	// Registered one by one with explicit methods, not as a nested "/api/admin/"
	// subtree: a method-less subtree pattern conflicts with "GET /" in Go's
	// mux (neither is more specific), and it would also swallow non-GET verbs
	// meant for the catch-all.
	route := func(pattern string, h http.HandlerFunc) {
		s.mux.Handle(pattern, withCache(cacheNoStore, s.adminAuth(h)))
	}
	route("GET /api/admin/posts", s.adminListWrap(st))
	route("POST /api/admin/posts", s.adminCreateWrap(st))
	route("PATCH /api/admin/posts/{id}", s.adminPatchWrap(st))
	route("DELETE /api/admin/posts/{id}", s.adminDeleteWrap(st))
	route("GET /api/admin/feedback", s.adminFeedbackWrap(st))
	route("GET /api/admin/stats", s.adminStatsWrap(st))
}

// adminAuth is a constant-time header compare. No sessions, no cookies: a
// header-authenticated API is not reachable from a cross-site form.
func (s *Server) adminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Admin-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.AdminToken)) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type adminPostJSON struct {
	ID        int64  `json:"id"`
	HashID    string `json:"hashid"`
	Body      string `json:"body"`
	Nick      string `json:"nick,omitempty"`
	Lang      string `json:"lang"`
	Likes     int    `json:"likes"`
	Deleted   bool   `json:"deleted"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Server) adminListWrap(st AdminStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.adminList(st, w, r) }
}

func (s *Server) adminList(st AdminStore, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := clamp(intParam(q.Get("limit"), 50), 1, 200)
	offset := max0(intParam(q.Get("offset"), 0))

	filter := store.DeletedAny
	switch store.DeletedFilter(q.Get("deleted")) {
	case store.DeletedOnly:
		filter = store.DeletedOnly
	case store.DeletedNo:
		filter = store.DeletedNo
	}

	term := strings.TrimSpace(text.Truncate(q.Get("q"), text.MaxSearchRunes))
	pattern := ""
	if term != "" {
		pattern = text.EscapeLike(term)
	}

	rows, total, err := st.AdminList(r.Context(), pattern, limit, offset, filter)
	if err != nil {
		s.log.Error("admin: list", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}

	items := make([]adminPostJSON, 0, len(rows))
	for _, p := range rows {
		items = append(items, adminPostJSON{
			ID:        p.ID,
			HashID:    s.ids.Encode(p.ID),
			Body:      p.Body,
			Nick:      p.Nick,
			Lang:      p.Lang,
			Likes:     p.Likes,
			Deleted:   p.Deleted,
			CreatedAt: p.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

type adminCreateReq struct {
	Body      string `json:"body"`
	Nick      string `json:"nick"`
	Lang      string `json:"lang"`
	Likes     int    `json:"likes"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Server) adminCreateWrap(st AdminStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.adminCreate(st, w, r) }
}

func (s *Server) adminCreate(st AdminStore, w http.ResponseWriter, r *http.Request) {
	var req adminCreateReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}
	body, err := text.SanitizeBody(req.Body, text.MaxBodyRunes)
	if mapTextErr(w, err) {
		return
	}
	nick, err := text.SanitizeNick(req.Nick)
	if mapTextErr(w, err) {
		return
	}

	createdAt := req.CreatedAt
	if createdAt <= 0 {
		createdAt = s.now().Unix()
	}
	likes := max0(req.Likes)

	id, err := st.AdminInsert(r.Context(), body, nick, req.Lang, likes, createdAt)
	if err != nil {
		s.log.Error("admin: insert", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id, "hashid": s.ids.Encode(id)})
}

type adminPatchReq struct {
	Body    *string `json:"body"`
	Nick    *string `json:"nick"`
	Likes   *int    `json:"likes"`
	Deleted *bool   `json:"deleted"`
}

func (s *Server) adminPatchWrap(st AdminStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.adminPatch(st, w, r) }
}

func (s *Server) adminPatch(st AdminStore, w http.ResponseWriter, r *http.Request) {
	id, ok := s.adminID(w, r)
	if !ok {
		return
	}

	var req adminPatchReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}

	patch := store.AdminPatch{}
	if req.Body != nil {
		body, err := text.SanitizeBody(*req.Body, text.MaxBodyRunes)
		if mapTextErr(w, err) {
			return
		}
		patch.Body = &body
	}
	if req.Nick != nil {
		nick, err := text.SanitizeNick(*req.Nick)
		if mapTextErr(w, err) {
			return
		}
		patch.Nick = &nick
	}
	if req.Likes != nil {
		v := max0(*req.Likes)
		patch.Likes = &v
	}
	patch.Deleted = req.Deleted

	if err := st.AdminUpdate(r.Context(), id, patch); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, codeNotFound)
			return
		}
		s.log.Error("admin: patch", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminDeleteWrap(st AdminStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.adminDelete(st, w, r) }
}

func (s *Server) adminDelete(st AdminStore, w http.ResponseWriter, r *http.Request) {
	id, ok := s.adminID(w, r)
	if !ok {
		return
	}
	if err := st.AdminHardDelete(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, codeNotFound)
			return
		}
		s.log.Error("admin: delete", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminFeedbackWrap(st AdminStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.adminFeedback(st, w, r) }
}

func (s *Server) adminFeedback(st AdminStore, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := clamp(intParam(q.Get("limit"), 100), 1, 200)
	offset := max0(intParam(q.Get("offset"), 0))

	rows, total, err := st.AdminFeedback(r.Context(), limit, offset)
	if err != nil {
		s.log.Error("admin: feedback", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}

	type fb struct {
		ID        int64  `json:"id"`
		Body      string `json:"body"`
		Contact   string `json:"contact,omitempty"`
		CreatedAt int64  `json:"created_at"`
	}
	items := make([]fb, 0, len(rows))
	for _, f := range rows {
		items = append(items, fb{ID: f.ID, Body: f.Body, Contact: f.Contact, CreatedAt: f.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) adminStatsWrap(st AdminStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.adminStats(st, w, r) }
}

func (s *Server) adminStats(st AdminStore, w http.ResponseWriter, r *http.Request) {
	now := s.now()
	_, offset := now.In(s.cfg.DisplayTZ).Zone()

	stats, err := st.Stats(r.Context(), now.Unix(), offset)
	if err != nil {
		s.log.Error("admin: stats", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}

	top := make([]map[string]any, 0, len(stats.Top))
	for _, t := range stats.Top {
		top = append(top, map[string]any{
			"id":      t.ID,
			"hashid":  s.ids.Encode(t.ID),
			"likes":   t.Likes,
			"excerpt": t.Excerpt,
		})
	}
	if stats.ByDay == nil {
		stats.ByDay = []store.DayCount{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"posts": map[string]int{
			"total": stats.Total, "live": stats.Live, "deleted": stats.Deleted,
			"last_24h": stats.Last24h, "last_7d": stats.Last7d,
		},
		"by_day": stats.ByDay,
		"top":    top,
		"like_histogram": map[string]int{
			"0": stats.LikeBucket[0], "1": stats.LikeBucket[1],
			"2": stats.LikeBucket[2], "3+": stats.LikeBucket[3],
		},
		"lang":         map[string]int{"zh": stats.LangZh, "en": stats.LangEn},
		"feedback":     map[string]int{"total": stats.FeedbackTotal, "last_7d": stats.FeedbackLast7d},
		"likes_rows":   stats.LikesRows,
		"generated_at": time.Now().Unix(),
	})
}

// adminID parses the internal id from the path. Admin endpoints take int64 ids,
// never hashids: one identifier per surface (DESIGN §13.5).
func (s *Server) adminID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return 0, false
	}
	return id, true
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func max0(v int) int {
	if v < 0 {
		return 0
	}
	return v
}
