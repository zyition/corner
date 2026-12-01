package render

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io/fs"
)

//go:embed scripts
var scriptsEmbedded embed.FS

// scripts holds the inline scripts by base name. They live in files, not in
// template text, because CSP hashes are byte-exact and html/template's JS
// escaper would happily rewrite an inline literal (DESIGN §10.4).
var scripts map[string][]byte

func init() {
	scripts = make(map[string][]byte)
	err := fs.WalkDir(scriptsEmbedded, "scripts", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(scriptsEmbedded, name)
		if err != nil {
			return err
		}
		base := name[len("scripts/"):]
		scripts[base] = b
		return nil
	})
	if err != nil {
		panic("render: embedded scripts: " + err.Error())
	}
}

func script(name string) []byte {
	b, ok := scripts[name]
	if !ok {
		panic("render: unknown script " + name)
	}
	return b
}

// Script returns one inline script, marked trusted so it is emitted verbatim:
// the bytes in the file are the bytes in the page are the bytes in the hash.
func Script(name string) template.JS {
	return template.JS(script(name))
}

// ScriptHash returns the CSP form of the script's SHA-256 (base64).
func ScriptHash(name string) string {
	sum := sha256.Sum256(script(name))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// MustScripts fails loudly at boot if a script is missing, so a typo cannot
// ship a page whose CSP silently blocks its own theme boot.
func MustScripts(names ...string) {
	for _, n := range names {
		if _, ok := scripts[n]; !ok {
			panic(fmt.Sprintf("render: missing script %q", n))
		}
	}
}
