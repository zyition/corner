package web

import (
	"context"
	"fmt"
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

var errNoWrites = fmt.Errorf("fakeStore: writes not supported here")

// fakeStore returns a fixed, already-ranked slice: the ranking itself is tested
// in the store package, and this layer must not re-rank anything.
type fakeStore struct {
	posts []store.Post
	err   error
}

func (f *fakeStore) Ping(ctx context.Context) error { return f.err }

func (f *fakeStore) CountLive(ctx context.Context) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return len(f.posts), nil
}

func (f *fakeStore) HomePage(ctx context.Context, cut24h, cut7d int64, limit, offset int) ([]store.Post, error) {
	if f.err != nil {
		return nil, f.err
	}
	if offset >= len(f.posts) {
		return nil, nil
	}
	end := offset + limit
	if end > len(f.posts) {
		end = len(f.posts)
	}
	return f.posts[offset:end], nil
}

func (f *fakeStore) RecentPage(ctx context.Context, limit, offset int) ([]store.Post, error) {
	if f.err != nil {
		return nil, f.err
	}
	if offset >= len(f.posts) {
		return nil, nil
	}
	end := offset + limit
	if end > len(f.posts) {
		end = len(f.posts)
	}
	return f.posts[offset:end], nil
}

func (f *fakeStore) Search(ctx context.Context, pattern string, limit, offset int) ([]store.Post, error) {
	if f.err != nil {
		return nil, f.err
	}
	needle := strings.Trim(pattern, "%")
	var hits []store.Post
	for _, p := range f.posts {
		if strings.Contains(strings.ToLower(p.Body), strings.ToLower(needle)) {
			hits = append(hits, p)
		}
	}
	if offset >= len(hits) {
		return nil, nil
	}
	end := offset + limit
	if end > len(hits) {
		end = len(hits)
	}
	return hits[offset:end], nil
}

func (f *fakeStore) GetLive(ctx context.Context, id int64) (store.Post, error) {
	for _, p := range f.posts {
		if p.ID == id {
			return p, nil
		}
	}
	return store.Post{}, store.ErrNotFound
}

func (f *fakeStore) SitemapPosts(ctx context.Context) ([]store.Post, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.posts, nil
}

// Write-side stubs: the read tests never touch them; mutableStore (api_test)
// overrides them with real behaviour.
func (f *fakeStore) InsertPost(ctx context.Context, body, nick, did, lang string, now int64) (int64, error) {
	return 0, errNoWrites
}

func (f *fakeStore) Like(ctx context.Context, postID int64, did string, now int64) (int, error) {
	return 0, errNoWrites
}

func (f *fakeStore) Unlike(ctx context.Context, postID int64, did string) (int, error) {
	return 0, errNoWrites
}

func (f *fakeStore) SoftDelete(ctx context.Context, postID int64, did string) error {
	return errNoWrites
}

func (f *fakeStore) InsertFeedback(ctx context.Context, body, contact string, now int64) (int64, error) {
	return 0, errNoWrites
}

// fixedNow sits in the middle of a bucket, so a test can never straddle one.
var fixedNow = time.Unix(1_700_000_000, 0).Truncate(6 * time.Hour).Add(90 * time.Minute)

func newTestServer(t *testing.T, st Store) *Server {
	t.Helper()
	cfg := config.Config{
		BaseURL:     "https://corner.test",
		HashidsSalt: "test-salt-1234",
		DisplayTZ:   time.UTC,
		Dev:         true,
		Addr:        ":0",
	}
	codec, err := ids.New(cfg.HashidsSalt)
	if err != nil {
		t.Fatalf("ids.New: %v", err)
	}
	return New(cfg, Deps{
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store: st,
		IDs:   codec,
		Now:   func() time.Time { return fixedNow },
	})
}

func seededStore(n int) *fakeStore {
	posts := make([]store.Post, n)
	for i := range posts {
		posts[i] = store.Post{
			ID:        int64(i + 1),
			Body:      fmt.Sprintf("post number %d", i+1),
			Nick:      "",
			Lang:      "en",
			Likes:     i % 5,
			CreatedAt: fixedNow.Unix() - int64(i)*3600,
		}
	}
	return &fakeStore{posts: posts}
}

func get(t *testing.T, s *Server, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestHomeRendersTwelveCards(t *testing.T) {
	w := get(t, newTestServer(t, seededStore(20)), "/", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	body := w.Body.String()
	if got := strings.Count(body, `<article class="note`); got != 12 {
		t.Fatalf("notes = %d, want 12", got)
	}
	if !strings.Contains(body, `class="home"`) {
		t.Error("body is missing the home class")
	}
	if !strings.Contains(body, `class="note-id"`) {
		t.Error("notes are missing the public id line")
	}
	// The hashid must be the public id, never the integer.
	if strings.Contains(body, `data-hashid="1"`) {
		t.Error("internal id leaked into the page")
	}
}

func TestHomeIsStableInsideBucket(t *testing.T) {
	// This is the cache contract: same bytes, twice.
	s := newTestServer(t, seededStore(20))
	a := get(t, s, "/", nil)
	b := get(t, s, "/", nil)
	if a.Body.String() != b.Body.String() {
		t.Fatal("two renders inside one bucket differ")
	}
	if a.Header().Get("ETag") == "" {
		t.Fatal("no ETag")
	}
	if a.Header().Get("ETag") != b.Header().Get("ETag") {
		t.Fatal("ETag is not stable inside a bucket")
	}
}

func TestNoVaryHeader(t *testing.T) {
	// Nothing about the response depends on a request header (DESIGN §12.1).
	for _, path := range []string{"/", "/healthz"} {
		w := get(t, newTestServer(t, seededStore(3)), path, map[string]string{"Accept-Language": "zh-CN"})
		if v := w.Header().Get("Vary"); v != "" {
			t.Fatalf("%s: Vary = %q, want none", path, v)
		}
	}
}

func TestLanguageHeaderCannotChangeHTML(t *testing.T) {
	s := newTestServer(t, seededStore(20))
	plain := get(t, s, "/", nil)
	zh := get(t, s, "/", map[string]string{"Accept-Language": "zh-CN,zh;q=0.9"})
	if plain.Body.String() != zh.Body.String() {
		t.Fatal("Accept-Language changed the HTML; server-side i18n has crept back in")
	}
}

func TestETagReturns304(t *testing.T) {
	s := newTestServer(t, seededStore(20))
	first := get(t, s, "/", nil)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("first response has no ETag")
	}
	if len(etag) != 10 || etag[0] != '"' || etag[9] != '"' {
		t.Fatalf("ETag %q is not the strong 8-hex body-hash form", etag)
	}

	second := get(t, s, "/", map[string]string{"If-None-Match": etag})
	if second.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", second.Code)
	}
	if second.Body.Len() != 0 {
		t.Fatalf("304 carried a body of %d bytes", second.Body.Len())
	}
	if second.Header().Get("ETag") != etag {
		t.Error("304 dropped the ETag")
	}
	if cc := second.Header().Get("Cache-Control"); cc == "" {
		t.Error("304 dropped Cache-Control")
	}
}

// The core regression: a cached page must never survive a write. The old ETag
// was computed from hand-picked render inputs, and the new-post case slipped
// out of the formula — a revalidation answered 304 and the browser stayed on a
// page without the new post, no matter how often it reloaded. With a body-hash
// ETag this failure is structural: any byte that changes changes the validator.
func TestNewPostInvalidatesCachedPage(t *testing.T) {
	st := newMutable()
	s := newWriteServer(t, st)

	first := get(t, s, "/", nil)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("home has no ETag")
	}

	w := postJSON(t, s, "/api/post",
		`{"body":"brand new sentence","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("post status = %d body=%s", w.Code, w.Body.String())
	}

	// Same URL, stale validator: must be a full 200 carrying the new post.
	re := get(t, s, "/", map[string]string{"If-None-Match": etag})
	if re.Code != http.StatusOK {
		t.Fatalf("revalidation with stale ETag = %d, want 200", re.Code)
	}
	if !strings.Contains(re.Body.String(), "brand new sentence") {
		t.Error("revalidated home does not contain the new post")
	}
}

// Same contract for history, in its most exposed form: a full page. The stale
// ETag formula was (version, page, page length) and a full page has constant
// length, so a new post left the validator untouched — 12 cached bytes that
// could never see post 13.
func TestNewPostInvalidatesCachedHistory(t *testing.T) {
	// perPage+1 posts: page 1 is full and overflows to page 2.
	st := &mutableStore{fakeStore: *seededStore(perPage + 1)}
	s := newWriteServer(t, st)

	first := get(t, s, "/history", nil)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("history has no ETag")
	}

	w := postJSON(t, s, "/api/post",
		`{"body":"brand new sentence","did":"`+testDid+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("post status = %d body=%s", w.Code, w.Body.String())
	}

	re := get(t, s, "/history", map[string]string{"If-None-Match": etag})
	if re.Code != http.StatusOK {
		t.Fatalf("revalidation with stale ETag = %d, want 200", re.Code)
	}
	if !strings.Contains(re.Body.String(), "brand new sentence") {
		t.Error("revalidated history does not contain the new post")
	}
}

func TestCacheHeaders(t *testing.T) {
	s := newTestServer(t, seededStore(3))

	// HTML revalidates every use; the ETag makes the common case a 304.
	for _, path := range []string{"/", "/history", "/p/" + s.ids.Encode(1), "/privacy"} {
		if cc := get(t, s, path, nil).Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", path, cc)
		}
	}
	// Content-hashed assets may live in a browser for a year.
	if cc := get(t, s, "/static/app.js?v=x", nil).Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("static Cache-Control = %q", cc)
	}
	// Machine endpoints keep their own policies (DESIGN §12.1).
	if cc := get(t, s, "/healthz", nil).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("healthz Cache-Control = %q, want no-store", cc)
	}
	if cc := get(t, s, "/robots.txt", nil).Header().Get("Cache-Control"); cc != "public, max-age=86400" {
		t.Errorf("robots Cache-Control = %q, want public, max-age=86400", cc)
	}
}

func TestHealthz(t *testing.T) {
	s := newTestServer(t, seededStore(1))
	w := get(t, s, "/healthz", nil)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "ok" {
		t.Fatalf("healthz = %d %q", w.Code, w.Body.String())
	}

	broken := newTestServer(t, &fakeStore{err: fmt.Errorf("db down")})
	w = get(t, broken, "/healthz", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("healthz with broken db = %d, want 503", w.Code)
	}
}

func TestEmptyHome(t *testing.T) {
	w := get(t, newTestServer(t, &fakeStore{}), "/", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Nobody has said anything yet.") {
		t.Fatal("empty state missing")
	}
}

func TestUnknownPathIs404(t *testing.T) {
	s := newTestServer(t, seededStore(3))
	for _, path := range []string{"/nope", "/p/abc", "/p/zzzzzzzzzzzzzzzzzzzz", "/nothing/here"} {
		w := get(t, s, path, nil)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, w.Code)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", path, cc)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	w := get(t, newTestServer(t, seededStore(1)), "/", nil)
	h := w.Header()
	for _, k := range []string{"Content-Security-Policy", "Referrer-Policy", "X-Content-Type-Options", "X-Frame-Options"} {
		if h.Get(k) == "" {
			t.Errorf("missing %s", k)
		}
	}
	if got := h.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
}

func TestLikeCountAlwaysRendered(t *testing.T) {
	w := get(t, newTestServer(t, seededStore(4)), "/", nil)
	body := w.Body.String()
	// seededStore gives likes 0,1,2,3: all four counters render, zeros included.
	if got := strings.Count(body, `<span class="n">`); got != 4 {
		t.Fatalf("count spans = %d, want 4 (one per note, including zeros)", got)
	}
	if strings.Contains(body, "shown") {
		t.Error("leftover threshold class in markup")
	}
	if !strings.Contains(body, `<span class="n">0</span>`) {
		t.Error("a zero count is not rendered")
	}
}

func TestETagMatches(t *testing.T) {
	// Strong comparison (RFC 9110 §8.8.3.2): the site only emits strong body
	// hashes, so a weak form from the client never matches.
	cases := []struct {
		header, etag string
		want         bool
	}{
		{"", `"deadbeef"`, false},
		{`"deadbeef"`, `"deadbeef"`, true},
		{`  "deadbeef"  `, `"deadbeef"`, true},
		{`*`, `"deadbeef"`, true},
		{`"aaaa1111", "deadbeef"`, `"deadbeef"`, true},
		{`W/"deadbeef"`, `"deadbeef"`, false},
		{`"deadbeef"`, `W/"deadbeef"`, false},
		{"deadbeef", `"deadbeef"`, false},
		{`"aaaa1111"`, `"deadbeef"`, false},
	}
	for _, c := range cases {
		if got := etagMatches(c.header, c.etag); got != c.want {
			t.Errorf("etagMatches(%q, %q) = %v, want %v", c.header, c.etag, got, c.want)
		}
	}
}
