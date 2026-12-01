package text

import (
	_ "embed"
	"strings"
	"unicode"
)

//go:embed words.txt
var wordsFile string

// Filter is a word list, lowercased and pre-split at boot.
//
// This is a speed bump, not a guarantee (SPEC §Abuse). It exists so that the
// default state of the wall is not hostile; it is not a moderation system.
type Filter struct {
	words []string
}

// LoadFilter parses the embedded list: one word per line, # comments.
func LoadFilter() *Filter {
	f := &Filter{}
	for _, line := range strings.Split(wordsFile, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f.words = append(f.words, strings.ToLower(line))
	}
	return f
}

// Banned reports whether s contains a filtered word.
//
// Latin words match at word boundaries only: a plain substring test would ban
// "Scunthorpe". CJK has no spaces, so there it is a substring test, which is why
// the list must not contain ambiguous single characters.
func (f *Filter) Banned(s string) bool {
	if f == nil || len(f.words) == 0 {
		return false
	}
	ls := strings.ToLower(s)
	for _, w := range f.words {
		if isASCIIWord(w) {
			if containsWord(ls, w) {
				return true
			}
			continue
		}
		if strings.Contains(ls, w) {
			return true
		}
	}
	return false
}

// Check runs the filter and reports ErrBanned, so callers can map it to a code.
func (f *Filter) Check(s string) error {
	if f.Banned(s) {
		return ErrBanned
	}
	return nil
}

func isASCIIWord(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// containsWord looks for needle at word boundaries: the characters on either
// side must not be letters or digits.
func containsWord(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	from := 0
	for {
		i := strings.Index(haystack[from:], needle)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(needle)
		leftOK := i == 0 || !isWordByte(haystack[i-1])
		rightOK := end == len(haystack) || !isWordByte(haystack[end])
		if leftOK && rightOK {
			return true
		}
		from = i + 1
		if from >= len(haystack) {
			return false
		}
	}
}

// isWordByte is ASCII-only on purpose: a CJK neighbour is not a "word
// character" in the Latin sense, so "操fuck" still matches at the boundary.
func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
