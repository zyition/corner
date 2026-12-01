// Package feed decides which twelve posts the home page shows.
//
// The whole package is a pure function of (time, row count). That is the point:
// two renders inside one six-hour bucket must produce identical rows so the
// HTTP cache is honest (DESIGN §7).
package feed

import "time"

const (
	// HomeSize is how many cards the home page renders (SPEC §Pages).
	HomeSize = 12
	// homePages is the rotation pool: homePages × HomeSize posts are eligible.
	homePages = 4
	// BucketSeconds is the six-hour rotation period.
	BucketSeconds = 6 * 60 * 60
)

// Window is the time-derived half of the home query.
//
// Start, Cut24h, Cut7d and Page depend only on the bucket, never on the exact
// instant: that is what makes the rendered page byte-identical for six hours.
type Window struct {
	Bucket int64 // unix / BucketSeconds
	Start  int64 // Bucket * BucketSeconds, unix seconds
	Cut24h int64 // Start - 86400
	Cut7d  int64 // Start - 7*86400
	Page   int   // 0..homePages-1

	// Set by WithTotal.
	Total  int
	Offset int
}

// WindowAt derives the window for the instant now.
func WindowAt(now time.Time) Window {
	b := now.Unix() / BucketSeconds
	start := b * BucketSeconds
	return Window{
		Bucket: b,
		Start:  start,
		Cut24h: start - 86400,
		Cut7d:  start - 7*86400,
		Page:   int(Mix64(uint64(b)) % homePages),
	}
}

// WithTotal clamps the offset so the last page is never short: with 13 posts
// and Page 3 we show posts 2..13 instead of an empty grid. Overlap with the
// previous page is fine — home is not a pager.
func (w *Window) WithTotal(total int) {
	w.Total = total
	off := w.Page * HomeSize
	if max := total - HomeSize; off > max {
		off = max
	}
	if off < 0 {
		off = 0
	}
	w.Offset = off
}

// Mix64 is the splitmix64 finalizer: three multiplies, no state, good avalanche
// on the tiny inputs we feed it (bucket numbers, post ids). Used for the
// rotation and for the hash-derived card padding (DESIGN §11.1).
func Mix64(x uint64) uint64 {
	x += 0x9E3779B97F4A7C15
	z := x
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}
