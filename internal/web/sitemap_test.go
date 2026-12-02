package web

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// parsedSitemap is what a test asserts against: the same shape the handler
// emits, plus a strictness check that the namespace is present.
type parsedSitemap struct {
	XMLName xml.Name `xml:"urlset"`
	XMLNS   string   `xml:"xmlns,attr"`
	URLs    []struct {
		Loc     string `xml:"loc"`
		Lastmod string `xml:"lastmod"`
	} `xml:"url"`
}

func parseSitemap(t *testing.T, body string) parsedSitemap {
	t.Helper()
	var doc parsedSitemap
	if err := xml.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("sitemap is not valid XML: %v\n%s", err, body)
	}
	if doc.XMLName.Local != "urlset" || doc.XMLNS != "http://www.sitemaps.org/schemas/sitemap/0.9" {
		t.Fatalf("bad urlset element/namespace: %q %q", doc.XMLName.Local, doc.XMLNS)
	}
	if len(doc.URLs) == 0 {
		t.Fatal("sitemap has no <url> entries")
	}
	return doc
}

func locs(doc parsedSitemap) map[string]struct{} {
	m := make(map[string]struct{}, len(doc.URLs))
	for _, u := range doc.URLs {
		m[u.Loc] = struct{}{}
	}
	return m
}

// The sitemap promised by robots.txt: fixed pages plus one permalink per live
// post, lastmod taken from the post's created_at (the only timestamp there is).
func TestSitemapListsFixedPagesAndLivePermalinks(t *testing.T) {
	s, _ := realServer(t)

	// The seed migration loaded 26 live posts. Delete one the honest way —
	// through the API, as its (fake) owner would — to prove deleted rows are
	// excluded.
	const did = "123e4567-e89b-42d3-a456-426614174000"
	w := postJSON(t, s, "/api/post", fmt.Sprintf(`{"body":"mine","did":"%s"}`, did), nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("post = %d %s", w.Code, w.Body.String())
	}
	var created struct {
		HashID string `json:"hashid"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.HashID == "" {
		t.Fatalf("post response: %v %q", err, w.Body.String())
	}
	// Seed rows belong to nobody, so delete the post we just made.
	if w := postJSON(t, s, "/api/delete", fmt.Sprintf(`{"hashid":"%s","did":"%s"}`, created.HashID, did), nil); w.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", w.Code, w.Body.String())
	}

	w = get(t, s, "/sitemap.xml", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Errorf("Content-Type = %q, want application/xml", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=3600" {
		t.Errorf("Cache-Control = %q, want public, max-age=3600 (DESIGN §12.1)", cc)
	}

	doc := parseSitemap(t, w.Body.String())

	// 4 fixed pages + 26 live seeds + 1 new post - 1 deleted.
	if want := 4 + 26 + 1 - 1; len(doc.URLs) != want {
		t.Errorf("url count = %d, want %d", len(doc.URLs), want)
	}

	have := locs(doc)
	for _, path := range []string{"/", "/history", "/privacy", "/feedback", "/p/" + s.ids.Encode(2), "/p/" + s.ids.Encode(26)} {
		if _, ok := have["https://corner.test"+path]; !ok {
			t.Errorf("missing <loc> %s", path)
		}
	}
	if _, ok := have["https://corner.test/p/"+created.HashID]; ok {
		t.Error("deleted post's permalink is in the sitemap")
	}
	for _, u := range doc.URLs {
		if !strings.HasPrefix(u.Loc, "https://corner.test/") {
			t.Errorf("<loc> %q is not on the configured BaseURL", u.Loc)
		}
	}

	// lastmod of a permalink is its own created_at, date-only.
	for _, u := range doc.URLs {
		if u.Lastmod != "" && len(u.Lastmod) != 10 {
			t.Errorf("<lastmod> %q is not a W3C date", u.Lastmod)
		}
	}
}

// An empty site is still a valid sitemap: the fixed pages without lastmod.
func TestSitemapEmptyStore(t *testing.T) {
	s := newTestServer(t, &fakeStore{})
	w := get(t, s, "/sitemap.xml", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	doc := parseSitemap(t, w.Body.String())
	if len(doc.URLs) != 4 {
		t.Fatalf("url count = %d, want 4 fixed pages", len(doc.URLs))
	}
	for _, u := range doc.URLs {
		if u.Lastmod != "" {
			t.Errorf("fixed page %q has lastmod on an empty site", u.Loc)
		}
	}
}
