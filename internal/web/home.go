package web

import (
	"fmt"
	"net/http"

	"github.com/zyition/corner/internal/feed"
	"github.com/zyition/corner/internal/render"
	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

// home renders the twelve cards of the current six-hour bucket.
//
// The response is a pure function of (bucket, live row count): the ETag encodes
// both, so a revalidation is free and a shared cache cannot serve two different
// shelves under one key.
//
// Every HTML ETag also carries the build version (render.Version): after a
// deploy, cached HTML must revalidate to a changed validator, never a 304. A
// 304 would leave the browser on old HTML whose ?v= asset URLs point at files
// the new binary serves with new bodies — old markup plus new JS/CSS is the
// mixed-version state that breaks i18n and friends.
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

	etag := fmt.Sprintf(`W/"h-%s-%d-%d-%d"`, render.Version(), win.Bucket, win.Page, win.Total)
	s.renderHTML(w, r, "home", data, http.StatusOK, etag)
}

// cards decorates rows for the template: public id, presentation classes,
// coarse label. Everything the template needs is decided here.
func (s *Server) cards(posts []store.Post, now int64) []CardView {
	out := make([]CardView, 0, len(posts))
	for i, p := range posts {
		out = append(out, s.cardAt(p, now, i))
	}
	return out
}

// cardAt renders one note. idx is the render position: the tilt sign alternates
// by index and the entrance delay is index-based, so callers must pass the real
// position in the list.
func (s *Server) cardAt(p store.Post, now int64, idx int) CardView {
	label := text.Humanize(p.CreatedAt, now, s.cfg.DisplayTZ)
	return CardView{
		HashID:  s.ids.Encode(p.ID),
		Class:   feed.ClassFor(p.ID, idx),
		Body:    p.Body,
		Nick:    p.Nick,
		Likes:   p.Likes,
		When:    label.Text,
		WhenKey: label.Key,
		WhenN:   label.N,
	}
}

// card is the single-note version (permalink, idx 0).
func (s *Server) card(p store.Post, now int64) CardView { return s.cardAt(p, now, 0) }
