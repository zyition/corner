package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

const testDid = "123e4567-e89b-42d3-a456-426614174000"

// mutableStore is fakeStore plus the write side, enough to exercise the API.
type mutableStore struct {
	fakeStore
	inserted  []store.Post
	deleted   map[int64]string
	nextID    int64
	likes     map[int64]map[string]bool
	owners    map[int64]string
	failWrite error
}

func newMutable() *mutableStore {
	return &mutableStore{
		fakeStore: fakeStore{posts: []store.Post{{ID: 1, Body: "first", Lang: "en", Likes: 2}}},
		deleted:   map[int64]string{},
		nextID:    2,
		likes:     map[int64]map[string]bool{},
		owners:    map[int64]string{1: testDid},
	}
}

func (m *mutableStore) InsertPost(ctx context.Context, body, nick, did, lang string, now int64) (int64, error) {
	if m.failWrite != nil {
		return 0, m.failWrite
	}
	id := m.nextID
	m.nextID++
	m.inserted = append(m.inserted, store.Post{ID: id, Body: body, Nick: nick, Lang: lang})
	m.fakeStore.posts = append([]store.Post{{ID: id, Body: body, Nick: nick, Lang: lang}}, m.fakeStore.posts...)
	return id, nil
}

func (m *mutableStore) Like(ctx context.Context, postID int64, did string, now int64) (int, error) {
	for _, p := range m.fakeStore.posts {
		if p.ID == postID {
			if m.likes[postID] == nil {
				m.likes[postID] = map[string]bool{}
			}
			m.likes[postID][did] = true
			return len(m.likes[postID]) + p.Likes, nil
		}
	}
	return 0, store.ErrNotFound
}

func (m *mutableStore) Unlike(ctx context.Context, postID int64, did string) (int, error) {
	for _, p := range m.fakeStore.posts {
		if p.ID == postID {
			delete(m.likes[postID], did)
			return len(m.likes[postID]) + p.Likes, nil
		}
	}
	return 0, store.ErrNotFound
}

func (m *mutableStore) SoftDelete(ctx context.Context, postID int64, did string) error {
	owner, ok := m.owners[postID]
	if !ok {
		return store.ErrNotFound
	}
	if owner != did {
		return store.ErrNotOwner
	}
	if _, gone := m.deleted[postID]; gone {
		return store.ErrNotFound
	}
	m.deleted[postID] = did
	// Mirror the real store: a soft-deleted row disappears from every
	// live read, including CountLive.
	for i, p := range m.fakeStore.posts {
		if p.ID == postID {
			m.fakeStore.posts = append(m.fakeStore.posts[:i], m.fakeStore.posts[i+1:]...)
			break
		}
	}
	return nil
}

func (m *mutableStore) InsertFeedback(ctx context.Context, body, contact string, now int64) (int64, error) {
	if m.failWrite != nil {
		return 0, m.failWrite
	}
	return 1, nil
}

// newWriteServer builds a server with a filter, so banned text is testable.
func newWriteServer(t *testing.T, st Store) *Server {
	t.Helper()
	s := newTestServer(t, st)
	s.filter = text.LoadFilter()
	return s
}

func postJSON(t *testing.T, s *Server, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad JSON %q: %v", w.Body.String(), err)
	}
	return out
}

func TestAPIPost(t *testing.T) {
	st := newMutable()
	s := newWriteServer(t, st)

	w := postJSON(t, s, "/api/post",
		`{"body":"  a   sentence  ","nick":"me","did":"`+testDid+`","lang":"zh"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	out := decodeBody(t, w)
	if out["ok"] != true || out["hashid"] == "" {
		t.Fatalf("response = %v", out)
	}
	// The seed store starts with one post, so after the insert the live
	// count must be 2 — the same number the home tally would render.
	if out["count"] != float64(2) {
		t.Errorf("count = %v, want 2", out["count"])
	}
	if len(st.inserted) != 1 {
		t.Fatalf("inserted %d rows", len(st.inserted))
	}
	if got := st.inserted[0]; got.Body != "a sentence" || got.Nick != "me" || got.Lang != "zh" {
		t.Fatalf("stored %+v", got)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestAPIPostCountMatchesLiveRows(t *testing.T) {
	st := newMutable()
	s := newWriteServer(t, st)

	w := postJSON(t, s, "/api/post", `{"body":"x","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	if got := decodeBody(t, w)["count"]; got != float64(2) {
		t.Errorf("first post: count = %v, want 2", got)
	}

	// The count must track the live table, so a soft delete drops it by
	// one: exactly what the home tally would show afterwards.
	st.owners[2] = testDid // the fake write path does not track owners itself
	if err := st.SoftDelete(context.Background(), 2, testDid); err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	w = postJSON(t, s, "/api/post", `{"body":"y","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	if got := decodeBody(t, w)["count"]; got != float64(2) {
		t.Errorf("after delete: count = %v, want 2", got)
	}
}

func TestAPIDeleteCountMatchesLiveRows(t *testing.T) {
	st := newMutable()
	s := newWriteServer(t, st)

	// Start from two live rows so the delete can be observed in both
	// directions of the tally.
	w := postJSON(t, s, "/api/post", `{"body":"x","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("post status = %d body=%s", w.Code, w.Body.String())
	}
	if got := decodeBody(t, w)["count"]; got != float64(2) {
		t.Fatalf("after post: count = %v, want 2", got)
	}

	w = postJSON(t, s, "/api/delete", `{"hashid":"`+s.ids.Encode(1)+`","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", w.Code, w.Body.String())
	}
	// The count must be read after the soft delete and exclude the deleted
	// row, exactly like the home render would afterwards.
	if got := decodeBody(t, w)["count"]; got != float64(1) {
		t.Errorf("after delete: count = %v, want 1", got)
	}

	st.owners[2] = testDid // the fake write path does not track owners itself
	w = postJSON(t, s, "/api/delete", `{"hashid":"`+s.ids.Encode(2)+`","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("second delete status = %d body=%s", w.Code, w.Body.String())
	}
	if got := decodeBody(t, w)["count"]; got != float64(0) {
		t.Errorf("after second delete: count = %v, want 0", got)
	}
}

func TestAPIPostRejections(t *testing.T) {
	s := newWriteServer(t, newMutable())
	cases := []struct {
		name, body string
		status     int
		code       string
	}{
		{"bad did", `{"body":"x","did":"seed:0001"}`, 400, "bad_did"},
		{"uppercase did", `{"body":"x","did":"123E4567-E89B-42D3-A456-426614174000"}`, 201, ""},
		{"empty body", `{"body":"   ","did":"` + testDid + `"}`, 400, "bad_body"},
		{"too long", `{"body":"` + strings.Repeat("字", 201) + `","did":"` + testDid + `"}`, 400, "too_large"},
		{"banned", `{"body":"you fucking idiot","did":"` + testDid + `"}`, 403, "banned_text"},
		{"not json", `nope`, 400, "bad_json"},
		{"huge", `{"body":"` + strings.Repeat("a", 5000) + `","did":"` + testDid + `"}`, 400, "bad_json"},
	}
	for _, c := range cases {
		w := postJSON(t, s, "/api/post", c.body, nil)
		if w.Code != c.status {
			t.Errorf("%s: status = %d, want %d (%s)", c.name, w.Code, c.status, w.Body.String())
			continue
		}
		if c.code != "" {
			if got := decodeBody(t, w)["error"].(map[string]any)["code"]; got != c.code {
				t.Errorf("%s: code = %v, want %v", c.name, got, c.code)
			}
		}
	}
}

func TestAPIWriteRequiresSameOrigin(t *testing.T) {
	s := newWriteServer(t, newMutable())
	body := `{"body":"x","did":"` + testDid + `"}`

	if w := postJSON(t, s, "/api/post", body, map[string]string{"Sec-Fetch-Site": "cross-site"}); w.Code != http.StatusForbidden {
		t.Errorf("cross-site: status = %d, want 403", w.Code)
	}
	if w := postJSON(t, s, "/api/post", body, map[string]string{"Origin": "https://evil.example"}); w.Code != http.StatusForbidden {
		t.Errorf("foreign origin: status = %d, want 403", w.Code)
	}
	if w := postJSON(t, s, "/api/post", body, map[string]string{"Origin": "https://corner.test"}); w.Code != http.StatusCreated {
		t.Errorf("own origin: status = %d, want 201", w.Code)
	}
	// No headers at all (curl, tests) must still work.
	if w := postJSON(t, s, "/api/post", body, nil); w.Code != http.StatusCreated {
		t.Errorf("no headers: status = %d, want 201", w.Code)
	}
}

func TestAPILikeUnlikeDelete(t *testing.T) {
	st := newMutable()
	s := newWriteServer(t, st)

	hashid := s.ids.Encode(1)

	w := postJSON(t, s, "/api/like", `{"hashid":"`+hashid+`","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("like status = %d %s", w.Code, w.Body.String())
	}
	if got := decodeBody(t, w)["likes"]; got != float64(3) {
		t.Fatalf("likes = %v, want 3", got)
	}

	w = postJSON(t, s, "/api/like", `{"hashid":"`+hashid+`","did":"`+testDid+`"}`, nil)
	if got := decodeBody(t, w)["likes"]; got != float64(3) {
		t.Fatalf("idempotent like = %v, want 3", got)
	}

	w = postJSON(t, s, "/api/unlike", `{"hashid":"`+hashid+`","did":"`+testDid+`"}`, nil)
	if got := decodeBody(t, w)["likes"]; got != float64(2) {
		t.Fatalf("after unlike = %v, want 2", got)
	}

	// Delete: wrong device first, then the owner.
	if w := postJSON(t, s, "/api/delete", `{"hashid":"`+hashid+`","did":"223e4567-e89b-42d3-a456-426614174000"}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("delete by stranger = %d, want 403", w.Code)
	}
	if w := postJSON(t, s, "/api/delete", `{"hashid":"`+hashid+`","did":"`+testDid+`"}`, nil); w.Code != http.StatusOK {
		t.Errorf("delete by owner = %d, want 200", w.Code)
	}

	// Unknown hashid and garbage both read as not_found.
	for _, h := range []string{"zzzzzzzzzzzzzzzzzzzz", s.ids.Encode(4242)} {
		if w := postJSON(t, s, "/api/like", `{"hashid":"`+h+`","did":"`+testDid+`"}`, nil); w.Code != http.StatusNotFound {
			t.Errorf("like %q = %d, want 404", h, w.Code)
		}
	}
}

func TestAPIFeedback(t *testing.T) {
	s := newWriteServer(t, newMutable())
	w := postJSON(t, s, "/api/feedback", `{"body":"hello","contact":"x@y","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d %s", w.Code, w.Body.String())
	}
	if w := postJSON(t, s, "/api/feedback", `{"body":"","did":"`+testDid+`"}`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("empty feedback = %d, want 400", w.Code)
	}
	if w := postJSON(t, s, "/api/feedback", `{"body":"x","did":"bad"}`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("bad did = %d, want 400", w.Code)
	}
}

func TestWriteEndpointsArePOSTOnly(t *testing.T) {
	// The method-less catch-all wins over "POST /api/post" for a GET, so the
	// answer is the styled 404 rather than a bare 405. That is fine: these
	// endpoints have no GET representation at all.
	s := newWriteServer(t, newMutable())
	req := httptest.NewRequest(http.MethodGet, "/api/post", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /api/post = %d, want 404", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("GET /api/post content type = %q", ct)
	}
}
