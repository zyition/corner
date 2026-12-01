package web

import (
	"net/http"
)

// cachePolicy is the Cache-Control value for a route class (DESIGN §12.1).
type cachePolicy string

const (
	cacheNoStore   cachePolicy = "no-store"
	cacheHTML30    cachePolicy = "public, max-age=30, s-maxage=30, stale-while-revalidate=300"
	cacheHTML60    cachePolicy = "public, max-age=60, s-maxage=60"
	cacheHTML300   cachePolicy = "public, max-age=300, s-maxage=300"
	cacheHour      cachePolicy = "public, max-age=3600"
	cacheDay       cachePolicy = "public, max-age=86400"
	cacheImmutable             = "public, max-age=31536000, immutable"
)

// withCache stamps the policy before the handler runs. A handler may override
// it for a specific response (a 404 branch, say) as long as it does so before
// writing the status line.
func withCache(p cachePolicy, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", string(p))
		h.ServeHTTP(w, r)
	})
}

// noStoreForErrors makes sure a 4xx/5xx is never cached under a URL that might
// become real later. The route it fell through may have set a cacheable policy
// (GET / matches every path), so this always overwrites.
func noStoreForErrors(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", string(cacheNoStore))
}

// notFound renders the 404 page. Render errors fall back to plain text inside
// renderHTML, so this cannot recurse.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	noStoreForErrors(w)
	d := s.page(r, "notfound")
	s.renderHTML(w, r, "notfound", d, http.StatusNotFound, "")
}

// serverError logs the cause and renders the 500 page.
func (s *Server) serverError(w http.ResponseWriter, r *http.Request, what string, err error) {
	s.log.Error("handler failed", "what", what, "err", err)
	noStoreForErrors(w)
	d := s.page(r, "error")
	s.renderHTML(w, r, "error", d, http.StatusInternalServerError, "")
}
