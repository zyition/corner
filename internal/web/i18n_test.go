package web

import (
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/zyition/corner/internal/render"
)

var (
	// data-i18n, data-i18n-aria and data-i18n-ph all carry a key.
	tmplKeyRE = regexp.MustCompile(`data-i18n(?:-aria|-ph)?="([^"]+)"`)
	jsKeyRE   = regexp.MustCompile(`"([a-z][a-z0-9._]*)"\s*:\s*"`)
)

// TestI18nKeyParity is the only guard against a silently untranslated string:
// every key used in a template must exist in both dictionaries, and the two
// dictionaries must agree on their key sets (DESIGN §16).
func TestI18nKeyParity(t *testing.T) {
	used := templateKeys(t)
	en := dictKeys(t, "en")
	zh := dictKeys(t, "zh")

	for _, k := range sortedKeys(used) {
		if !en[k] {
			t.Errorf("template key %q missing from en", k)
		}
		if !zh[k] {
			t.Errorf("template key %q missing from zh", k)
		}
	}

	for _, k := range sortedKeys(en) {
		if !zh[k] {
			t.Errorf("en key %q missing from zh", k)
		}
	}
	for _, k := range sortedKeys(zh) {
		if !en[k] {
			t.Errorf("zh key %q missing from en", k)
		}
	}

	// Keys the client uses from app.js: not visible in templates, but just as
	// load-bearing.
	for _, k := range []string{"compose.rejected", "compose.too_long", "compose.error", "feedback.error", "compose.sending",
		"time.today", "time.yesterday", "time.days_ago",
		"error.not_yours", "error.gone", "error.server", "error.network",
		"card.delete", "card.delete_aria"} {
		if !en[k] || !zh[k] {
			t.Errorf("JS key %q missing from a dictionary", k)
		}
	}
}

func templateKeys(t *testing.T) map[string]bool {
	t.Helper()
	used := map[string]bool{}

	err := fs.WalkDir(render.Templates, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(render.Templates, name)
		if err != nil {
			return err
		}
		for _, m := range tmplKeyRE.FindAllStringSubmatch(string(b), -1) {
			if strings.Contains(m[1], "{{") {
				continue // dynamic key (the card's time label); checked by the Go side
			}
			used[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates: %v", err)
	}
	if len(used) < 20 {
		t.Fatalf("only %d i18n keys found in templates; the regex or the markup broke", len(used))
	}
	return used
}

// dictKeys extracts the keys of one language block by brace matching, which is
// enough for a file we control.
func dictKeys(t *testing.T, lang string) map[string]bool {
	t.Helper()
	b, err := fs.ReadFile(render.Static, "i18n.js")
	if err != nil {
		t.Fatalf("read i18n.js: %v", err)
	}
	src := string(b)

	start := strings.Index(src, lang+": {")
	if start < 0 {
		t.Fatalf("dictionary %q not found", lang)
	}
	start = strings.Index(src[start:], "{") + start
	depth := 0
	end := -1
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		t.Fatalf("unbalanced dictionary %q", lang)
	}

	keys := map[string]bool{}
	for _, m := range jsKeyRE.FindAllStringSubmatch(src[start:end], -1) {
		keys[m[1]] = true
	}
	if len(keys) < 20 {
		t.Fatalf("only %d keys parsed from %q", len(keys), lang)
	}
	return keys
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
