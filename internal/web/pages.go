package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/zyition/corner/internal/feed"
	"github.com/zyition/corner/internal/render"
	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

// perPage is the history page size (SPEC §Pages).
const perPage = 30

// labelNow is the instant every coarse label is measured against: the current
// bucket start, never time.Now(). Same rule as the home window, so a page
// cannot drift inside a cache period (DESIGN §7.2).
func (s *Server) labelNow() int64 { return feed.WindowAt(s.now()).Start }

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	page := intParam(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * perPage

	// limit+1 tells us whether a next page exists without a second COUNT.
	posts, err := s.store.RecentPage(r.Context(), perPage+1, offset)
	if err != nil {
		s.serverError(w, r, "history query", err)
		return
	}
	hasNext := len(posts) > perPage
	if hasNext {
		posts = posts[:perPage]
	}

	d := s.page(r, "history")
	d.Cards = s.cards(posts, s.labelNow())
	d.Pager = Pager{
		Page:    page,
		HasPrev: page > 1,
		HasNext: hasNext,
		PrevURL: historyURL(page - 1),
		NextURL: historyURL(page + 1),
		Label:   fmt.Sprintf("p %d", page),
	}

	// Like every HTML ETag, this carries the build version: after a deploy the
	// validator must change, or a 304 would pin old HTML against new static
	// assets (see home).
	s.renderHTML(w, r, "history", d, http.StatusOK,
		fmt.Sprintf(`W/"l-%s-%d-%d"`, render.Version(), page, offset+len(posts)))
}

func historyURL(page int) string {
	if page <= 1 {
		return "/history"
	}
	return "/history?page=" + strconv.Itoa(page)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(text.Truncate(r.URL.Query().Get("q"), text.MaxSearchRunes))

	d := s.page(r, "search")
	d.Query = q

	if q != "" {
		posts, err := s.store.Search(r.Context(), "%"+text.EscapeLike(q)+"%", perPage+1, 0)
		if err != nil {
			s.serverError(w, r, "search query", err)
			return
		}
		if len(posts) > perPage {
			posts = posts[:perPage]
		}
		d.Cards = s.cards(posts, s.labelNow())
	}

	// Search responses are keyed by ?q= in the cache and must not be indexed.
	s.renderHTML(w, r, "search", d, http.StatusOK, "")
}

func (s *Server) permalink(w http.ResponseWriter, r *http.Request) {
	id, ok := s.ids.Decode(r.PathValue("hashid"))
	if !ok {
		s.notFound(w, r)
		return
	}

	p, err := s.store.GetLive(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, "permalink query", err)
		return
	}

	card := s.card(p, s.labelNow())
	d := s.page(r, "permalink")
	d.Post = &card
	// The permalink is canonical, and its own card is the description: no
	// second sentence is invented for a shared link.
	excerpt := text.Truncate(singleLine(p.Body), 120)
	d.Title = "corner — " + text.Truncate(singleLine(p.Body), 60)
	d.Description = excerpt

	s.renderHTML(w, r, "permalink", d, http.StatusOK,
		fmt.Sprintf(`W/"p-%s-%d-%d-%d"`, render.Version(), p.ID, p.Likes, p.CreatedAt))
}

func (s *Server) privacy(w http.ResponseWriter, r *http.Request) {
	s.renderHTML(w, r, "privacy", s.page(r, "privacy"), http.StatusOK, "")
}

func (s *Server) feedbackForm(w http.ResponseWriter, r *http.Request) {
	// A form page is per-visitor state at best; never let a proxy keep it.
	w.Header().Set("Cache-Control", string(cacheNoStore))
	s.renderHTML(w, r, "feedback", s.page(r, "feedback"), http.StatusOK, "")
}

// singleLine flattens a body for <title>/OG, where a newline would break the
// tag.
func singleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func intParam(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
