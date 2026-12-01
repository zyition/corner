package web

import (
	"io/fs"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/zyition/corner/internal/render"
)

// staticFS returns the embedded asset tree. Wrapped in a func so that the
// dependency direction stays explicit (web -> render, never the reverse).
func staticFS() fs.FS { return render.Static }

// middleware is the standard decorator shape. The chain is applied outermost
// first, matching DESIGN §4.2.
type middleware func(http.Handler) http.Handler

func chain(h http.Handler, ms ...middleware) http.Handler {
	for i := len(ms) - 1; i >= 0; i-- {
		h = ms[i](h)
	}
	return h
}

// statusRecorder captures what the handler actually wrote, for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// recoverPanic turns a panic into a 500 without leaking a stack to the client.
func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "value", v, "stack", string(debug.Stack()))
				w.Header().Set("Cache-Control", string(cacheNoStore))
				plainText(w, http.StatusInternalServerError, "500 internal error\n")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// accessLog logs method, route pattern, status, size and duration.
//
// It never logs the query string, the client address, or any header: the
// privacy contract in SPEC is a property of this function as much as of the
// database schema.
func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		s.log.Info("request",
			"method", r.Method,
			"route", route,
			"status", rec.status,
			"bytes", rec.bytes,
			"dur_ms", strconv.FormatInt(time.Since(start).Milliseconds(), 10),
		)
	})
}

// securityHeaders sets the static response headers of DESIGN §10.4.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// buildCSP assembles the policy. scriptHashes are base64 SHA-256 digests of the
// inline scripts (theme boot, i18n pass); passing none yields a policy that
// allows only same-origin script files, which is correct until those land.
func buildCSP(scriptHashes []string) string {
	var b strings.Builder
	b.WriteString("default-src 'none'; script-src 'self'")
	for _, h := range scriptHashes {
		b.WriteString(" 'sha256-")
		b.WriteString(h)
		b.WriteString("'")
	}
	b.WriteString("; style-src 'self'; img-src 'self' data:; connect-src 'self'")
	b.WriteString("; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	return b.String()
}
