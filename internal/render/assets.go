// Package render owns everything that ends up in a response body: templates,
// scripts and static assets. All of it is embedded, so the binary is the whole
// program.
package render

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"path"
)

//go:embed static
var embedded embed.FS

var (
	// Static is the embedded asset tree, rooted at the static directory.
	// Served by http.FileServerFS at /static/.
	Static fs.FS

	// assets maps a file name to its content hash. Computed once at package
	// init: the tree is a build-time constant, so there is nothing to
	// invalidate.
	assets map[string]string
)

func init() {
	sub, err := fs.Sub(embedded, "static")
	if err != nil {
		panic("render: embedded static tree: " + err.Error())
	}
	Static = sub

	assets = make(map[string]string)
	err = fs.WalkDir(sub, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(sub, name)
		if err != nil {
			return err
		}
		assets[name] = Hash(b)[:8]
		return nil
	})
	if err != nil {
		panic("render: hashing static tree: " + err.Error())
	}
}

// Hash returns the hex SHA-256 of b. Used for asset versioning (?v=) and for
// CSP script hashes.
func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Asset returns a cache-busting URL for an embedded static file, e.g.
// "/static/style.css?v=1a2b3c4d". The version makes it safe to serve these
// with a one-year immutable Cache-Control.
func Asset(name string) string {
	v, ok := assets[path.Clean(name)]
	if !ok {
		// A missing asset is a build error, not a runtime condition: fail on
		// the very first render instead of shipping a 404 URL.
		panic("render: unknown asset " + name)
	}
	return "/static/" + name + "?v=" + v
}
