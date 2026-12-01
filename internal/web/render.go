package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	"github.com/zyition/corner/internal/render"
)

// PageData is everything a page needs. One struct for all pages; nil/zero
// sections are simply not rendered by the template that does not use them.
type PageData struct {
	Path        string
	Title       string
	Description string
	Canonical   string
	BaseURL     string
	NoIndex     bool // search results and forms: do not index

	// Inline scripts, emitted verbatim (template.JS) so their CSP hashes match
	// the bytes in render/scripts/*.
	ThemeScript template.JS
	I18nScript  template.JS

	Home   bool
	Narrow bool   // prose-like pages keep the 42rem measure
	Count  int    // live sentences, for the hero tally
	Query  string // search term

	Cards []CardView
	Post  *CardView // permalink
	Pager Pager
}

// Asset resolves a static file to "/static/x?v=<hash>". It must be a method,
// not a func field: text/template refuses to call a struct field with
// arguments ("has arguments but cannot be invoked as function").
func (d PageData) Asset(name string) string { return render.Asset(name) }

// CardView is a store.Post decorated for display. By the time the template sees
// it, every decision has been made: no logic in templates.
type CardView struct {
	HashID   string
	Body     string
	Nick     string
	Likes    int
	ShowLike bool   // likes >= 3: below that the count is noise (SPEC §Card)
	When     string // English text, e.g. "3 days ago"
	WhenKey  string // data-i18n key
	WhenN    int    // data-i18n-n
	Pad      string // "p-1-2"
	Gap      string // "g-1"
}

// Pager is the history footer.
type Pager struct {
	Page    int
	HasPrev bool
	HasNext bool
	PrevURL string
	NextURL string
	Label   string
}

// views holds one template set per page. Each set is a clone of the master
// (base + partials) with exactly one page defining "main", which is how
// html/template does inheritance (DESIGN §5.2).
type views struct {
	sets map[string]*template.Template
}

func newViews() *views {
	master := template.Must(
		template.New("corner").ParseFS(render.Templates, "base.html", "partials/*.html"),
	)

	entries, err := fs.ReadDir(render.Templates, "pages")
	if err != nil {
		panic("web: read pages: " + err.Error())
	}

	sets := make(map[string]*template.Template, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".html")
		set := template.Must(master.Clone())
		// A broken template must never reach a request.
		template.Must(set.ParseFS(render.Templates, "pages/"+e.Name()))
		sets[name] = set
	}
	return &views{sets: sets}
}

func (v *views) render(buf *bytes.Buffer, page string, data PageData) error {
	set, ok := v.sets[page]
	if !ok {
		return fmt.Errorf("web: no template set for page %q", page)
	}
	return set.ExecuteTemplate(buf, "base", data)
}

// renderHTML renders into a buffer and only then writes headers and body, so a
// template error cannot produce a half-written 200 (DESIGN §4.3).
//
// etag is derived from the inputs that shape the page, never from the body:
// a revalidation must cost no render and no query (DESIGN §12.2).
func (s *Server) renderHTML(w http.ResponseWriter, r *http.Request, page string, data PageData, status int, etag string) {
	if etag != "" {
		w.Header().Set("ETag", etag)
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	var buf bytes.Buffer
	if err := s.views.render(&buf, page, data); err != nil {
		s.log.Error("render failed", "page", page, "err", err)
		plainText(w, http.StatusInternalServerError, "500 internal error\n")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// etagMatches implements the weak comparison of RFC 9110 for If-None-Match,
// which is all a single-validator site needs.
func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	if strings.TrimSpace(header) == "*" {
		return true
	}
	want := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(part), "W/") == want {
			return true
		}
	}
	return false
}

// page starts the data for a page: title, description, canonical, assets.
// Chrome text is English only; the browser translates it (DESIGN §9).
func (s *Server) page(r *http.Request, name string) PageData {
	d := PageData{
		Path:        r.URL.Path,
		BaseURL:     s.cfg.BaseURL,
		Title:       "corner",
		Description: "Say one small thing. A small anonymous place to leave one sentence.",
		Canonical:   s.cfg.BaseURL + r.URL.Path,
		ThemeScript: render.Script("theme.js"),
		I18nScript:  render.Script("i18n-pass.js"),
	}
	switch name {
	case "home":
		d.Home = true
		d.Title = "corner — Say one small thing."
	case "history":
		d.Title = "corner — Everything"
	case "search":
		d.Title = "corner — Search"
		d.NoIndex = true
	case "feedback":
		d.Title = "corner — Write to me"
		d.NoIndex = true
		d.Narrow = true
	case "privacy":
		d.Title = "corner — Privacy"
		d.Description = "What corner keeps: nothing about you."
		d.Narrow = true
	case "permalink":
		// One sentence is a reading page, not a wall.
		d.Narrow = true
	case "notfound":
		d.Title = "corner — not here"
		d.NoIndex = true
		d.Narrow = true
	case "error":
		d.Title = "corner — something broke"
		d.NoIndex = true
		d.Narrow = true
	}
	return d
}
