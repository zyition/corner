package render

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sort"
)

// buildVersion is a stamp over every embedded file (static tree, scripts,
// templates), computed once at package init. HTML ETags carry it so that every
// deploy invalidates browser-cached HTML: without it, a deploy that changes no
// cache-relevant input (bucket, page, total, ...) would answer a revalidation
// with 304, leaving the browser on the old HTML while /static/ — which ignores
// query strings and has no per-deploy validator anyway — serves the new
// JS/CSS. Old HTML referencing old ?v= URLs plus new asset bodies is exactly
// the mixed-version breakage the cache design is meant to prevent.
var buildVersion string

func init() {
	h := sha256.New()
	for _, tree := range []embed.FS{embedded, scriptsEmbedded, templatesEmbedded} {
		var names []string
		err := fs.WalkDir(tree, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			names = append(names, name)
			return nil
		})
		if err != nil {
			panic("render: walking embedded tree for version: " + err.Error())
		}
		// Sorted so the digest is independent of WalkDir's traversal order.
		sort.Strings(names)
		for _, name := range names {
			b, err := fs.ReadFile(tree, name)
			if err != nil {
				panic("render: reading embedded file for version: " + err.Error())
			}
			// Name then content, in one stream: renaming a file, moving it
			// between trees, or editing it all change the digest.
			_, _ = h.Write([]byte(name))
			_, _ = h.Write(b)
		}
	}
	buildVersion = hex.EncodeToString(h.Sum(nil))[:8]
}

// Version returns the short build stamp over all embedded assets. It is
// constant for the life of the binary: the embedded trees are build-time
// constants, so there is nothing to invalidate at runtime.
func Version() string {
	return buildVersion
}
