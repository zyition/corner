// Package text is the pure-string half of the site: body sanitising, coarse
// time labels, the profanity speed bump. No HTTP, no SQL, no globals.
package text

import (
	"fmt"
	"time"
)

// Label is a rendered relative time plus what the client needs to translate it.
//
// The server computes the number (from the bucket start, see DESIGN §7.2) and
// the browser only substitutes words. A visitor with a skewed clock therefore
// cannot make the page disagree with the cached render.
type Label struct {
	Text string // English, e.g. "3 days ago"
	Key  string // i18n key, e.g. "time.days_ago"
	N    int    // substitution for %d, 0 unless Key is time.days_ago
}

// Humanize turns a creation timestamp into a coarse label. now must be the
// six-hour bucket start, not time.Now(), so the output is stable per bucket.
//
// There is no absolute-date fallback in v1: very old posts read "412 days ago",
// which is honest if inelegant. Add a time.date key when it starts to hurt.
func Humanize(createdAt, now int64, loc *time.Location) Label {
	d := dayDiff(createdAt, now, loc)
	switch {
	case d <= 0:
		return Label{Text: "today", Key: "time.today"}
	case d == 1:
		return Label{Text: "yesterday", Key: "time.yesterday"}
	default:
		return Label{Text: fmt.Sprintf("%d days ago", d), Key: "time.days_ago", N: d}
	}
}

// dayDiff counts calendar days between two instants in loc. Computed from
// midnight to midnight so a DST change cannot produce 23- or 25-hour "days".
func dayDiff(from, to int64, loc *time.Location) int {
	a := time.Unix(from, 0).In(loc)
	b := time.Unix(to, 0).In(loc)
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	start := time.Date(ay, am, ad, 0, 0, 0, 0, loc)
	end := time.Date(by, bm, bd, 0, 0, 0, 0, loc)
	return int(end.Sub(start).Hours() / 24)
}
