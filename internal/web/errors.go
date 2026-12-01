package web

import (
	"io"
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
	cacheImmutable cachePolicy = "public, max-age=31536000, immutable"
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

// plainText writes a tiny text response. No Vary, ever: the output does not
// depend on any request header (DESIGN §12.1).
func plainText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, body) //nolint:errcheck // nothing to do if the client left
}

// notFound always reports no-store. The route it fell through may have set a
// cacheable policy (GET / matches every path), and a 404 must never be cached
// under a URL that might become real later.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", string(cacheNoStore))
	plainText(w, http.StatusNotFound, "404 not found\n")
}
