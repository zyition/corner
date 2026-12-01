// Package web is the transport layer: routing, middleware, HTTP shapes.
// It knows about requests; it does not know about SQL (see store) and only
// formats data it is handed (see render).
package web

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/zyition/corner/internal/config"
)

// HealthChecker is the only thing this layer needs from the database.
type HealthChecker interface {
	Ping(ctx context.Context) error
}

// Server holds the dependencies of every handler. There is no global state.
type Server struct {
	cfg    config.Config
	log    *slog.Logger
	health HealthChecker

	mux *http.ServeMux
	csp string
}

// New wires the routes. The returned Server is safe for concurrent use once
// Handler has been called.
func New(cfg config.Config, log *slog.Logger, health HealthChecker) *Server {
	s := &Server{
		cfg:    cfg,
		log:    log,
		health: health,
		mux:    http.NewServeMux(),
	}
	s.csp = buildCSP(nil)
	s.routes()
	return s
}

// Handler applies the middleware chain, outermost first (DESIGN §4.2).
func (s *Server) Handler() http.Handler {
	return chain(s.mux,
		s.recoverPanic,
		s.accessLog,
		s.securityHeaders,
	)
}

func (s *Server) routes() {
	// Meta / machine endpoints.
	s.handle("GET /healthz", cacheNoStore, http.HandlerFunc(s.healthz))
	s.handle("GET /robots.txt", cacheDay, http.HandlerFunc(s.robots))
	s.handle("GET /static/", cacheImmutable, http.StripPrefix("/static/", http.FileServerFS(staticFS())))

	// Catch-all. More specific patterns registered above always win, so this
	// only sees genuinely unknown paths.
	s.mux.Handle("/", withCache(cacheNoStore, http.HandlerFunc(s.notFound)))
}

// handle registers a route together with its caching policy, so the policy
// table of DESIGN §12.1 stays adjacent to the routes it describes.
func (s *Server) handle(pattern string, p cachePolicy, h http.Handler) {
	s.mux.Handle(pattern, withCache(p, h))
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if s.health != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 300*time.Millisecond)
		defer cancel()
		if err := s.health.Ping(ctx); err != nil {
			s.log.Warn("healthz: db unreachable", "err", err)
			plainText(w, http.StatusServiceUnavailable, "db\n")
			return
		}
	}
	plainText(w, http.StatusOK, "ok\n")
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	plainText(w, http.StatusOK, "User-agent: *\nAllow: /\n\nSitemap: "+s.cfg.BaseURL+"/sitemap.xml\n")
}
