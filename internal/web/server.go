// Package web is the transport layer: routing, middleware, HTTP shapes.
// It knows about requests; it does not know about SQL (see store) and only
// formats data it is handed (see render).
package web

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/zyition/corner/internal/abuse"
	"github.com/zyition/corner/internal/config"
	"github.com/zyition/corner/internal/ids"
	"github.com/zyition/corner/internal/render"
	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

// Store is the slice of the database this layer is allowed to see. Narrow on
// purpose: adding a query means changing this interface, which is a review.
type Store interface {
	Ping(ctx context.Context) error
	CountLive(ctx context.Context) (int, error)
	HomePage(ctx context.Context, cut24h, cut7d int64, limit, offset int) ([]store.Post, error)
	RecentPage(ctx context.Context, limit, offset int) ([]store.Post, error)
	Search(ctx context.Context, pattern string, limit, offset int) ([]store.Post, error)
	GetLive(ctx context.Context, id int64) (store.Post, error)
	SitemapPosts(ctx context.Context) ([]store.Post, error)

	InsertPost(ctx context.Context, body, nick, did, lang string, now int64) (int64, error)
	Like(ctx context.Context, postID int64, did string, now int64) (int, error)
	Unlike(ctx context.Context, postID int64, did string) (int, error)
	SoftDelete(ctx context.Context, postID int64, did string) error
	InsertFeedback(ctx context.Context, body, contact string, now int64) (int64, error)
}

// Deps is the constructor argument bundle.
type Deps struct {
	Log    *slog.Logger
	Store  Store
	IDs    *ids.Codec
	Filter *text.Filter
	// Now is the clock, injectable so tests can sit inside one six-hour bucket.
	// Nil means time.Now.
	Now func() time.Time
}

// Server holds the dependencies of every handler. There is no global state.
type Server struct {
	cfg    config.Config
	log    *slog.Logger
	store  Store
	ids    *ids.Codec
	filter *text.Filter
	views  *views
	now    func() time.Time

	mux *http.ServeMux
	csp string
}

// New wires the routes and parses the templates. It panics on a broken
// template: that is a build error, not a runtime condition.
func New(cfg config.Config, d Deps) *Server {
	if d.Now == nil {
		d.Now = time.Now
	}
	s := &Server{
		cfg:    cfg,
		log:    d.Log,
		store:  d.Store,
		ids:    d.IDs,
		filter: d.Filter,
		views:  newViews(),
		now:    d.Now,
		mux:    http.NewServeMux(),
	}
	render.MustScripts("theme.js", "i18n-pass.js")
	if s.cfg.AdminToken != "" {
		admin, ok := d.Store.(AdminStore)
		if !ok {
			// A store that cannot serve admin routes is a wiring bug, not a
			// runtime condition: fail at boot.
			panic("web: ADMIN_TOKEN is set but the store does not implement AdminStore")
		}
		s.adminRoutes(admin)
	}

	s.csp = buildCSP([]string{
		render.ScriptHash("theme.js"),
		render.ScriptHash("i18n-pass.js"),
	})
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
	// Pages.
	// Pages. HTML is never trusted to a clock: `no-cache` forces a revalidate
	// on every use, and the ETag turns that into a 304 when nothing changed.
	// A deploy therefore reaches every browser on the next navigation, while
	// unchanged views still cost one conditional request each. The heavy
	// assets stay on the one-year immutable policy — their URLs are
	// content-hashed (`?v=<sha8>`), so freshness is carried by the HTML.
	s.handle("GET /", cacheNoCache, http.HandlerFunc(s.home))
	s.handle("GET /history", cacheNoCache, http.HandlerFunc(s.history))
	s.handle("GET /search", cacheNoCache, http.HandlerFunc(s.search))
	s.handle("GET /p/{hashid}", cacheNoCache, http.HandlerFunc(s.permalink))
	s.handle("GET /privacy", cacheNoCache, http.HandlerFunc(s.privacy))
	s.handle("GET /feedback", cacheNoStore, http.HandlerFunc(s.feedbackForm))

	// Writes. Every one is same-origin only and never cached.
	s.write("POST /api/post", http.HandlerFunc(s.apiPost))
	s.write("POST /api/like", http.HandlerFunc(s.apiLike))
	s.write("POST /api/unlike", http.HandlerFunc(s.apiUnlike))
	s.write("POST /api/delete", http.HandlerFunc(s.apiDelete))
	s.write("POST /api/feedback", http.HandlerFunc(s.apiFeedback))

	// Meta / machine endpoints.
	s.handle("GET /healthz", cacheNoStore, http.HandlerFunc(s.healthz))
	s.handle("GET /robots.txt", cacheDay, http.HandlerFunc(s.robots))
	s.handle("GET /sitemap.xml", cacheHour, http.HandlerFunc(s.sitemap))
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

// write registers a mutating route: no-store plus the cross-site guard.
func (s *Server) write(pattern string, h http.Handler) {
	s.mux.Handle(pattern, withCache(cacheNoStore, abuse.Guard(s.cfg.BaseURL, h)))
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Millisecond)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.log.Warn("healthz: db unreachable", "err", err)
		plainText(w, http.StatusServiceUnavailable, "db\n")
		return
	}
	plainText(w, http.StatusOK, "ok\n")
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	plainText(w, http.StatusOK, "User-agent: *\nAllow: /\n\nSitemap: "+s.cfg.BaseURL+"/sitemap.xml\n")
}
