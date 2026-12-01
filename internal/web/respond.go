package web

import (
	"io"
	"log/slog"
	"net/http"
)

// plainText writes a tiny text response. No Vary, ever: the output does not
// depend on any request header (DESIGN §12.1).
func plainText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, body) //nolint:errcheck // nothing to do if the client left
}

// logger is the request-scoped logger, kept here so handlers do not reach into
// the Server struct for one field.
func (s *Server) logger() *slog.Logger { return s.log }
