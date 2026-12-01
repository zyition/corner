// Package text is the pure-string half of the site: body sanitising, coarse
// time labels, the profanity speed bump. No HTTP, no SQL, no globals.
package text

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits from SPEC §Abuse / §Card.
const (
	MaxBodyRunes    = 200
	MaxNickRunes    = 24
	MaxContactRunes = 120
	MaxSearchRunes  = 64
	MaxFeedback     = 2000
)

var (
	ErrEmpty    = errors.New("text: empty")
	ErrTooLong  = errors.New("text: too long")
	ErrBadUTF8  = errors.New("text: invalid utf-8")
	ErrBadDid   = errors.New("text: bad did")
	ErrBanned   = errors.New("text: rejected by the filter")
	ErrBadField = errors.New("text: bad field")
)

// didRE is deliberately strict: 36 bytes of hex and dashes. Everything else is
// rejected, which also makes the reserved 'seed:' namespace unreachable by a
// client (SPEC §Identity).
var didRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidDid reports whether s is an acceptable device id.
func ValidDid(s string) bool { return didRE.MatchString(s) }

// ValidLang reports whether s is a language we know. Anything else means "the
// client did not say", which the caller treats as en.
func ValidLang(s string) bool { return s == "zh" || s == "en" }

// Runes counts characters, not bytes.
func Runes(s string) int { return utf8.RuneCountInString(s) }

// Truncate cuts s to at most n runes.
func Truncate(s string, n int) string {
	if Runes(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// EscapeLike makes s literal inside a LIKE pattern: the caller still has to put
// `ESCAPE '\'` in the SQL, or the escaping silently matches nothing.
func EscapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// SanitizeBody is the one path user text takes before it is stored. Order
// matters (DESIGN §5.6); run once on write, store the result.
func SanitizeBody(raw string, limit int) (string, error) {
	s, err := clean(raw)
	if err != nil {
		return "", err
	}
	s = collapseLines(s)
	if s == "" {
		return "", ErrEmpty
	}
	if Runes(s) > limit {
		return "", ErrTooLong
	}
	return s, nil
}

// SanitizeNick is SanitizeBody for a single line, allowing empty.
func SanitizeNick(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	s, err := clean(raw)
	if err != nil {
		return "", err
	}
	s = strings.ReplaceAll(s, "\n", " ")
	if s == "" {
		return "", nil
	}
	if Runes(s) > MaxNickRunes {
		return "", ErrTooLong
	}
	return s, nil
}

// SanitizeContact is a single-line optional field: an address, or anything.
func SanitizeContact(raw string) (string, error) {
	s, err := SanitizeNick(raw)
	if err != nil {
		return "", err
	}
	if Runes(s) > MaxContactRunes {
		return "", ErrTooLong
	}
	return s, nil
}

// clean validates and strips: invalid UTF-8, CRLF, control characters, runs of
// horizontal whitespace. It leaves newlines alone; collapseLines handles those.
func clean(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", ErrBadUTF8
	}
	if strings.IndexByte(raw, 0) >= 0 {
		return "", ErrBadUTF8 // NUL: never valid, never stored
	}

	var b strings.Builder
	b.Grow(len(raw))

	for _, r := range strings.ReplaceAll(raw, "\r\n", "\n") {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '\t' || r == '\u00a0':
			b.WriteRune(' ')
		case r == utf8.RuneError:
			// A lone continuation byte survived ValidString only as U+FFFD from
			// a literal replacement char; keep it, it is valid text.
			b.WriteRune(r)
		case unicode.IsControl(r):
			// strip
		default:
			b.WriteRune(r)
		}
	}

	// Collapse runs of spaces and trim the ends of each line.
	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), nil
}

// collapseLines turns 3+ consecutive newlines into exactly two (a paragraph
// break) and drops blank lines at the edges.
func collapseLines(s string) string {
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		if line == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
