package text

import (
	"testing"
	"time"
)

func TestHumanize(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skipf("no tzdata: %v", err)
	}

	// 2024-05-01 12:00:00 +08:00
	now := time.Date(2024, 5, 1, 12, 0, 0, 0, loc).Unix()
	ago := func(d time.Duration) int64 { return now - int64(d.Seconds()) }

	cases := []struct {
		name string
		ts   int64
		text string
		key  string
		n    int
	}{
		{"same second", now, "today", "time.today", 0},
		{"earlier today", ago(11 * time.Hour), "today", "time.today", 0},
		{"yesterday late", ago(12*time.Hour + 30*time.Minute), "yesterday", "time.yesterday", 0},
		{"three days", ago(3 * 24 * time.Hour), "3 days ago", "time.days_ago", 3},
		{"a week", ago(7 * 24 * time.Hour), "7 days ago", "time.days_ago", 7},
		{"future clamps to today", now + 86400, "today", "time.today", 0},
	}
	for _, c := range cases {
		got := Humanize(c.ts, now, loc)
		if got.Text != c.text || got.Key != c.key || got.N != c.n {
			t.Errorf("%s: got %+v, want {%s %s %d}", c.name, got, c.text, c.key, c.n)
		}
	}
}

func TestHumanizeAcrossDayBoundary(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	// 00:30 local on day 2, post made at 23:30 local on day 1: one calendar day,
	// not 59 minutes.
	now := time.Date(2024, 5, 2, 0, 30, 0, 0, loc).Unix()
	post := time.Date(2024, 5, 1, 23, 30, 0, 0, loc).Unix()
	if got := Humanize(post, now, loc); got.Text != "yesterday" {
		t.Fatalf("got %q, want yesterday", got.Text)
	}
}
