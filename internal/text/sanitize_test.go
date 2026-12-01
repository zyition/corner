package text

import (
	"errors"
	"strings"
	"testing"
)

func TestSanitizeBody(t *testing.T) {
	cases := []struct {
		name, in, want string
		err            error
	}{
		{"plain", "hello", "hello", nil},
		{"trims", "  hello  ", "hello", nil},
		{"collapses spaces", "a    b", "a b", nil},
		{"trims each line", "a  \n   b", "a\nb", nil},
		{"keeps one blank line", "a\n\n\n\nb", "a\n\nb", nil},
		{"strips control", "a\x07b", "ab", nil},
		{"crlf", "a\r\nb", "a\nb", nil},
		{"tabs to spaces", "a\tb", "a b", nil},
		{"blank", "   \n\n ", "", ErrEmpty},
		{"nul", "a\x00b", "", ErrBadUTF8},
		{"bad utf8", string([]byte{0xff, 0xfe}), "", ErrBadUTF8},
		{"cjk counts runes", strings.Repeat("字", 200), strings.Repeat("字", 200), nil},
		{"201 cjk", strings.Repeat("字", 201), "", ErrTooLong},
		{"emoji is one rune", strings.Repeat("🙂", 200), strings.Repeat("🙂", 200), nil},
	}
	for _, c := range cases {
		got, err := SanitizeBody(c.in, MaxBodyRunes)
		if !errors.Is(err, c.err) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSanitizeNick(t *testing.T) {
	if got, err := SanitizeNick("  "); got != "" || err != nil {
		t.Fatalf("blank nick = %q, %v; want empty", got, err)
	}
	if got, err := SanitizeNick(" 小明 \n 二 "); got != "小明 二" || err != nil {
		t.Fatalf("nick = %q, %v", got, err)
	}
	if _, err := SanitizeNick(strings.Repeat("x", MaxNickRunes+1)); err == nil {
		t.Fatal("long nick accepted")
	}
}

func TestValidDid(t *testing.T) {
	good := "123e4567-e89b-42d3-a456-426614174000"
	if !ValidDid(good) {
		t.Fatalf("%q rejected", good)
	}
	for _, bad := range []string{
		"", "seed:0001", "123e4567e89b42d3a456426614174000",
		"123E4567-E89B-42D3-A456-426614174000", // uppercase: normalise before calling
		"123e4567-e89b-42d3-a456-42661417400",
		"123e4567-e89b-42d3-a456-4266141740000",
	} {
		if ValidDid(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	got := EscapeLike(`100%_a\b`)
	want := `100\%\_a\\b`
	if got != want {
		t.Fatalf("EscapeLike = %q, want %q", got, want)
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("héllo", 3); got != "hél" {
		t.Fatalf("Truncate = %q", got)
	}
	if got := Truncate("ab", 5); got != "ab" {
		t.Fatalf("Truncate = %q", got)
	}
}

func TestFilterWordBoundaries(t *testing.T) {
	f := LoadFilter()
	if f.Banned("I live in Scunthorpe") {
		t.Error("Scunthorpe was banned")
	}
	if !f.Banned("fuck this") {
		t.Error("fuck was not banned")
	}
	if !f.Banned("FUCK") {
		t.Error("case folding broken")
	}
	if !f.Banned("好傻逼啊") {
		t.Error("cjk substring match broken")
	}
	if f.Banned("dickensian literature") {
		t.Error("substring leak: dickensian")
	}
	if f.Check("clean sentence") != nil {
		t.Error("clean sentence rejected")
	}
	if !errors.Is(f.Check("you bitch"), ErrBanned) {
		t.Error("Check did not report ErrBanned")
	}
}
