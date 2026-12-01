// Package abuse holds the cheap, stateless checks that sit in front of writes.
//
// There is no rate limiter and no access to the client address anywhere in this
// program (SPEC §Abuse). These checks only look at headers the browser attaches
// to the request itself.
package abuse

import (
	"net/http"
	"net/url"
)

// Guard rejects cross-site writes.
//
// Two independent signals, both browser-supplied:
//   - Sec-Fetch-Site: cross-site means another origin initiated this.
//   - Origin, when present, must match our own host.
//
// This is not authentication; it just stops a random page from making its
// visitors post here with their browsers.
func Guard(baseURL string, next http.Handler) http.Handler {
	own := ""
	if u, err := url.Parse(baseURL); err == nil {
		own = u.Host
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			deny(w)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != own {
				deny(w)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// deny writes the same JSON shape as the rest of the API, without importing the
// web package (this package must stay dependency-free).
func deny(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	w.Write([]byte(`{"error":{"code":"cross_site"}}`)) //nolint:errcheck
}
