package feed

import "strconv"

// A note's look is derived from its id, not from anything random: the same post
// always gets the same paper, tilt, offset and tape, so a cached page and a
// fresh render agree (and nothing jumps between reloads).
//
// Five independent dimensions, all emitted as discrete CSS classes — never an
// inline style, because the CSP is style-src 'self':
//
//	paper-N   which of the five paper tints
//	tilt-N    how far the note is rotated (0.5 .. 2.0 degrees)
//	off-N     vertical jitter inside its grid row (0 .. 24px)
//	taped     whether it has a strip of tape
//	lean-p/n  sign of the rotation; strict alternation in render order
//	dly-N     entrance delay index, first 12 notes only
type Skin struct {
	Paper int
	Tilt  int
	Off   int
	Taped bool
	Lean  int // +1 or -1
	Delay int // 0..11, or -1 for "no delay"
}

// skinDelayMax is how many notes take part in the staggered entrance.
const skinDelayMax = 12

// SkinFor derives the presentation of the post id at render position idx.
//
// idx must be the position in the list as rendered, because lean alternates by
// order: with a Grid, consecutive DOM items are consecutive cells in a row, so
// alternating the sign guarantees a row never leans one way.
func SkinFor(id int64, idx int) Skin {
	h := Mix64(uint64(id))

	s := Skin{
		Paper: int(h % 5),
		Tilt:  int((h>>8)%4) + 1, // tilt-1..tilt-4 => 0.5/1.0/1.5/2.0deg
		Off:   int((h >> 16) % 4),
		Taped: (h>>24)%3 == 0,
		Lean:  1,
		Delay: -1,
	}
	if idx%2 == 1 {
		s.Lean = -1
	}
	if idx >= 0 && idx < skinDelayMax {
		s.Delay = idx
	}
	return s
}

// Class returns the class list, e.g.
// "paper-2 tilt-3 off-1 lean-p dly-4 taped".
func (s Skin) Class() string {
	out := "paper-" + strconv.Itoa(s.Paper) +
		" tilt-" + strconv.Itoa(s.Tilt) +
		" off-" + strconv.Itoa(s.Off)
	if s.Lean < 0 {
		out += " lean-n"
	} else {
		out += " lean-p"
	}
	if s.Delay >= 0 {
		out += " dly-" + strconv.Itoa(s.Delay)
	}
	if s.Taped {
		out += " taped"
	}
	return out
}

// ClassFor is the one-liner the web layer uses.
func ClassFor(id int64, idx int) string { return SkinFor(id, idx).Class() }
