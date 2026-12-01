package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zyition/corner/internal/config"
	"github.com/zyition/corner/internal/ids"
	"github.com/zyition/corner/internal/store"
)

const testAdminToken = "test-admin-token"

type fakeAdmin struct {
	*mutableStore
	posts    []store.AdminPost
	feedback []store.Feedback
	nextID   int64
}

func newFakeAdmin() *fakeAdmin {
	f := &fakeAdmin{mutableStore: newMutable(), nextID: 100}
	f.posts = []store.AdminPost{
		{Post: store.Post{ID: 1, Body: "public one", Lang: "en", Likes: 3}, Did: testDid},
		{Post: store.Post{ID: 2, Body: "gone", Lang: "zh"}, Did: testDid, Deleted: true},
	}
	return f
}

func (f *fakeAdmin) AdminList(ctx context.Context, q string, limit, offset int, filter store.DeletedFilter) ([]store.AdminPost, int, error) {
	var out []store.AdminPost
	for _, p := range f.posts {
		if filter == store.DeletedOnly && !p.Deleted {
			continue
		}
		if filter == store.DeletedNo && p.Deleted {
			continue
		}
		if q != "" && !strings.Contains(p.Body, q) {
			continue
		}
		out = append(out, p)
	}
	total := len(out)
	if offset > len(out) {
		return nil, total, nil
	}
	if offset+limit > len(out) {
		limit = len(out) - offset
	}
	return out[offset : offset+limit], total, nil
}

func (f *fakeAdmin) AdminInsert(ctx context.Context, body, nick, lang string, likes int, createdAt int64) (int64, error) {
	id := f.nextID
	f.nextID++
	p := store.Post{ID: id, Body: body, Nick: nick, Lang: lang, Likes: likes, CreatedAt: createdAt}
	f.posts = append(f.posts, store.AdminPost{Post: p, Did: "admin"})
	// Keep the read-side view in sync, so /history sees it too.
	f.fakeStore.posts = append([]store.Post{p}, f.fakeStore.posts...)
	return id, nil
}

func (f *fakeAdmin) AdminUpdate(ctx context.Context, id int64, p store.AdminPatch) error {
	for i := range f.posts {
		if f.posts[i].ID != id {
			continue
		}
		if p.Body != nil {
			f.posts[i].Body = *p.Body
		}
		if p.Nick != nil {
			f.posts[i].Nick = *p.Nick
		}
		if p.Likes != nil {
			f.posts[i].Likes = *p.Likes
		}
		if p.Deleted != nil {
			f.posts[i].Deleted = *p.Deleted
		}
		return nil
	}
	return store.ErrNotFound
}

func (f *fakeAdmin) AdminHardDelete(ctx context.Context, id int64) error {
	for i := range f.posts {
		if f.posts[i].ID == id {
			f.posts = append(f.posts[:i], f.posts[i+1:]...)
			for j := range f.fakeStore.posts {
				if f.fakeStore.posts[j].ID == id {
					f.fakeStore.posts = append(f.fakeStore.posts[:j], f.fakeStore.posts[j+1:]...)
					break
				}
			}
			return nil
		}
	}
	return store.ErrNotFound
}

func (f *fakeAdmin) AdminFeedback(ctx context.Context, limit, offset int) ([]store.Feedback, int, error) {
	return f.feedback, len(f.feedback), nil
}

func (f *fakeAdmin) Stats(ctx context.Context, now int64, tzOffset int) (store.Stats, error) {
	return store.Stats{
		Total: 2, Live: 1, Deleted: 1,
		ByDay:      []store.DayCount{{Day: "2025-01-01", Posts: 2}},
		Top:        []store.TopPost{{ID: 1, Likes: 3, Excerpt: "public one"}},
		LikeBucket: [4]int{0, 0, 0, 1},
		LangEn:     1,
		LikesRows:  4,
	}, nil
}

func newAdminServer(t *testing.T, st Store, token string) *Server {
	t.Helper()
	cfg := config.Config{
		BaseURL:     "https://corner.test",
		HashidsSalt: "test-salt-1234",
		DisplayTZ:   time.UTC,
		AdminToken:  token,
		Dev:         true,
	}
	codec, err := ids.New(cfg.HashidsSalt)
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, Deps{
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store: st,
		IDs:   codec,
		Now:   func() time.Time { return fixedNow },
	})
}

func adminReq(t *testing.T, s *Server, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Admin-Token", token)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestAdminAuth(t *testing.T) {
	s := newAdminServer(t, newFakeAdmin(), testAdminToken)

	if w := adminReq(t, s, "GET", "/api/admin/stats", "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("no header = %d, want 401", w.Code)
	}
	if w := adminReq(t, s, "GET", "/api/admin/stats", "", "wrong"); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong token = %d, want 401", w.Code)
	}
	if w := adminReq(t, s, "GET", "/api/admin/stats", "", testAdminToken); w.Code != http.StatusOK {
		t.Errorf("right token = %d, want 200", w.Code)
	}
	if cc := adminReq(t, s, "GET", "/api/admin/stats", "", testAdminToken).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestAdminSurfaceIs404WithoutToken(t *testing.T) {
	// No ADMIN_TOKEN: the routes are not registered at all, so even a correct
	// looking header gets the styled 404 (DESIGN §14.5).
	s := newAdminServer(t, newFakeAdmin(), "")
	for _, path := range []string{"/api/admin/stats", "/api/admin/posts", "/api/admin/feedback"} {
		for _, token := range []string{"", testAdminToken} {
			w := adminReq(t, s, "GET", path, "", token)
			if w.Code != http.StatusNotFound {
				t.Errorf("%s (token %q) = %d, want 404", path, token, w.Code)
			}
		}
	}
}

func TestAdminListAndCreate(t *testing.T) {
	st := newFakeAdmin()
	s := newAdminServer(t, st, testAdminToken)

	w := adminReq(t, s, "GET", "/api/admin/posts?limit=10", "", testAdminToken)
	if w.Code != http.StatusOK {
		t.Fatalf("list = %d", w.Code)
	}
	var list struct {
		Items []struct {
			ID     int64  `json:"id"`
			HashID string `json:"hashid"`
			Body   string `json:"body"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("list json: %v", err)
	}
	if list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("list = %+v", list)
	}
	if list.Items[0].HashID == "" || list.Items[0].ID != 1 {
		t.Fatalf("item is missing id or hashid: %+v", list.Items[0])
	}

	w = adminReq(t, s, "POST", "/api/admin/posts", `{"body":"from the operator","nick":"op"}`, testAdminToken)
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", w.Code, w.Body.String())
	}
	var created struct {
		ID     int64  `json:"id"`
		HashID string `json:"hashid"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("create json: %v", err)
	}
	if created.ID == 0 || created.HashID == "" {
		t.Fatalf("create = %+v", created)
	}

	// It reaches the public list too.
	if !strings.Contains(get(t, s, "/history", nil).Body.String(), "from the operator") {
		t.Error("admin-created post is not visible on /history")
	}
}

func TestAdminPatchAndDelete(t *testing.T) {
	st := newFakeAdmin()
	s := newAdminServer(t, st, testAdminToken)

	if w := adminReq(t, s, "PATCH", "/api/admin/posts/1", `{"likes":42,"deleted":true}`, testAdminToken); w.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", w.Code, w.Body.String())
	}
	if got := st.posts[0]; got.Likes != 42 || !got.Deleted {
		t.Fatalf("patch did not apply: %+v", got)
	}

	if w := adminReq(t, s, "PATCH", "/api/admin/posts/999", `{"likes":1}`, testAdminToken); w.Code != http.StatusNotFound {
		t.Errorf("patch missing = %d, want 404", w.Code)
	}
	if w := adminReq(t, s, "PATCH", "/api/admin/posts/abc", `{"likes":1}`, testAdminToken); w.Code != http.StatusBadRequest {
		t.Errorf("patch bad id = %d, want 400", w.Code)
	}

	if w := adminReq(t, s, "DELETE", "/api/admin/posts/1", "", testAdminToken); w.Code != http.StatusOK {
		t.Fatalf("delete = %d", w.Code)
	}
	if w := adminReq(t, s, "DELETE", "/api/admin/posts/1", "", testAdminToken); w.Code != http.StatusNotFound {
		t.Errorf("delete twice = %d, want 404", w.Code)
	}
}

func TestAdminStatsShape(t *testing.T) {
	s := newAdminServer(t, newFakeAdmin(), testAdminToken)
	w := adminReq(t, s, "GET", "/api/admin/stats", "", testAdminToken)
	if w.Code != http.StatusOK {
		t.Fatalf("stats = %d", w.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("stats json: %v", err)
	}
	for _, k := range []string{"posts", "by_day", "top", "like_histogram", "lang", "feedback", "likes_rows"} {
		if _, ok := got[k]; !ok {
			t.Errorf("stats is missing %q", k)
		}
	}
	top := got["top"].([]any)[0].(map[string]any)
	if top["hashid"] == "" {
		t.Error("top post is missing its hashid")
	}
}

func TestAdminFeedbackShape(t *testing.T) {
	st := newFakeAdmin()
	st.feedback = []store.Feedback{{ID: 7, Body: "a note", Contact: "x@y", CreatedAt: 1}}
	s := newAdminServer(t, st, testAdminToken)

	w := adminReq(t, s, "GET", "/api/admin/feedback", "", testAdminToken)
	if w.Code != http.StatusOK {
		t.Fatalf("feedback = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"a note"`) {
		t.Fatalf("feedback body = %s", w.Body.String())
	}
}
