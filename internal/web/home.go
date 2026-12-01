package web

import (
	"fmt"
	"net/http"

	"github.com/zyition/corner/internal/feed"
	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

// home renders the twelve cards of the current six-hour bucket.
//
// The response is a pure function of (bucket, live row count): the ETag encodes
// both, so a revalidation is free and a shared cache cannot serve two different
// shelves under one key.
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		s.notFound(w, r)
		return
	}

	ctx := r.Context()
	win := feed.WindowAt(s.now())

	total, err := s.store.CountLive(ctx)
	if err != nil {
		s.serverError(w, r, "count live posts", err)
		return
	}
	win.WithTotal(total)

	posts, err := s.store.HomePage(ctx, win.Cut24h, win.Cut7d, feed.HomeSize, win.Offset)
	if err != nil {
		s.serverError(w, r, "home page query", err)
		return
	}

	data := s.page(r, "home")
	data.Count = total
	data.Cards = s.cards(posts, win.Start)

	etag := fmt.Sprintf(`W/"h-%d-%d-%d"`, win.Bucket, win.Page, win.Total)
	s.renderHTML(w, r, "home", data, http.StatusOK, etag)
}

// cards decorates rows for the template: public id, hash-derived spacing,
// coarse label. Everything the template needs is decided here.
func (s *Server) cards(posts []store.Post, now int64) []CardView {
	out := make([]CardView, 0, len(posts))
	for _, p := range posts {
		out = append(out, s.card(p, now))
	}
	return out
}

// card is the single-row version, used by the permalink page.
func (s *Server) card(p store.Post, now int64) CardView {
	label := text.Humanize(p.CreatedAt, now, s.cfg.DisplayTZ)
	return CardView{
		HashID:   s.ids.Encode(p.ID),
		Body:     p.Body,
		Nick:     p.Nick,
		Likes:    p.Likes,
		ShowLike: p.Likes >= 3,
		When:     label.Text,
		WhenKey:  label.Key,
		WhenN:    label.N,
		Pad:      feed.PadClass(p.ID),
		Gap:      feed.GapClass(p.ID),
	}
}
