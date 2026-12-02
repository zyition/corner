package web

import (
	"encoding/xml"
	"net/http"
	"time"
)

// sitemapURL is one <url> entry of the sitemap. lastmod uses the sitemap
// protocol's W3C date; date-only is chosen over a full timestamp because the
// only timestamp the schema stores is created_at, and a per-day resolution is
// all a crawler can meaningfully use (SPEC privacy: no other timestamps exist).
type sitemapURL struct {
	Loc     string `xml:"loc"`
	Lastmod string `xml:"lastmod,omitempty"`
}

// sitemapDoc marshals into the sitemap protocol's namespace. Field order is
// the element order: loc, then lastmod.
type sitemapDoc struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

// sitemap renders the sitemap that robots.txt advertises: the four fixed
// pages plus every live post's permalink. Cache policy is DESIGN §12.1's
// `public, max-age=3600`.
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	posts, err := s.store.SitemapPosts(r.Context())
	if err != nil {
		s.serverError(w, r, "sitemap query", err)
		return
	}

	doc := sitemapDoc{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}

	// The fixed pages change only when a post appears or disappears, so their
	// lastmod is the newest live post's created_at — the last moment any of
	// them can have changed.
	var newest int64
	for _, p := range posts {
		if p.CreatedAt > newest {
			newest = p.CreatedAt
		}
	}
	if newest > 0 {
		lastmod := time.Unix(newest, 0).UTC().Format(time.DateOnly)
		doc.URLs = append(doc.URLs,
			sitemapURL{Loc: s.cfg.BaseURL + "/", Lastmod: lastmod},
			sitemapURL{Loc: s.cfg.BaseURL + "/history", Lastmod: lastmod},
			sitemapURL{Loc: s.cfg.BaseURL + "/privacy", Lastmod: lastmod},
			sitemapURL{Loc: s.cfg.BaseURL + "/feedback", Lastmod: lastmod},
		)
	} else {
		doc.URLs = append(doc.URLs,
			sitemapURL{Loc: s.cfg.BaseURL + "/"},
			sitemapURL{Loc: s.cfg.BaseURL + "/history"},
			sitemapURL{Loc: s.cfg.BaseURL + "/privacy"},
			sitemapURL{Loc: s.cfg.BaseURL + "/feedback"},
		)
	}

	// Permalinks last, newest id first (id order ≈ created order, and is the
	// stable key the permalinks are built from).
	for _, p := range posts {
		doc.URLs = append(doc.URLs, sitemapURL{
			Loc:     s.cfg.BaseURL + "/p/" + s.ids.Encode(p.ID),
			Lastmod: time.Unix(p.CreatedAt, 0).UTC().Format(time.DateOnly),
		})
	}

	out, err := xml.Marshal(doc)
	if err != nil {
		// Marshalling plain strings and integers cannot fail; a failure here is
		// a programming error, and the 500 page is the honest answer.
		s.serverError(w, r, "sitemap marshal", err)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}
