package web

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
)

var inlineScriptRE = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// Every inline script must be allowed by the CSP, byte for byte. This is the
// test DESIGN §16 asks for: it catches html/template escaping drift, which
// would otherwise show up only as a silent CSP violation in the console.
func TestCSPHashesMatchInlineScripts(t *testing.T) {
	s := newTestServer(t, seededStore(3))
	w := get(t, s, "/", nil)

	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("CSP does not allow same-origin scripts: %q", csp)
	}

	bodies := inlineScriptRE.FindAllStringSubmatch(w.Body.String(), -1)
	if len(bodies) != 2 {
		t.Fatalf("inline scripts = %d, want 2 (theme boot + i18n pass)", len(bodies))
	}
	for _, m := range bodies {
		sum := sha256.Sum256([]byte(m[1]))
		want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(csp, want) {
			t.Errorf("inline script %q is not in the CSP (want %s)", firstLine(m[1]), want)
		}
	}
}

// The theme boot must parse before the stylesheet, and the i18n pass must be
// the last thing in the document. Both are load-bearing (DESIGN §10.2, §9.5).
func TestScriptPlacement(t *testing.T) {
	s := newTestServer(t, seededStore(3))
	body := get(t, s, "/", nil).Body.String()

	theme := strings.Index(body, `getItem("corner.theme")`)
	style := strings.Index(body, "<link rel=\"stylesheet\"")
	if theme < 0 || style < 0 || theme > style {
		t.Fatalf("theme boot (at %d) must come before the stylesheet (at %d)", theme, style)
	}

	lastScript := strings.LastIndex(body, "<script>")
	if close := strings.LastIndex(body, "</body>"); lastScript < 0 || lastScript > close {
		t.Fatalf("inline pass must be inside body, before </body>")
	}
	rest := body[lastScript:]
	if strings.Contains(rest, "<main") || strings.Contains(rest, "<footer") {
		t.Fatalf("i18n pass is not the last element in the document")
	}
}

// The heart is a sprite reference: same shape server-side and client-side, and
// the outline/solid switch lives in CSS, not in the markup.
func TestHeartSprite(t *testing.T) {
	body := get(t, newTestServer(t, seededStore(2)), "/", nil).Body.String()

	if !strings.Contains(body, `<symbol id="i-heart"`) {
		t.Fatal("heart symbol is missing")
	}
	if !strings.Contains(body, `href="#i-heart"`) {
		t.Fatal("cards do not reference the heart symbol")
	}
	if strings.Contains(body, "♡") || strings.Contains(body, "♥") {
		t.Error("a text heart glyph is still present; the SVG is the only source")
	}
	if strings.Contains(body, `aria-pressed="true"`) {
		t.Error("SSR markup claims a liked state; that is the client's business")
	}
}

func TestThemeToggleMarkup(t *testing.T) {
	s := newTestServer(t, seededStore(3))
	body := get(t, s, "/", nil).Body.String()

	for _, want := range []string{
		`id="theme-toggle"`,
		`id="theme-glyph"`,
		`id="theme-label"`,
		`data-i18n="theme.auto"`,
		`<html lang="en">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %s", want)
		}
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
