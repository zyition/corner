package feed

import "strconv"

// Card layout comes from the internal id, not the public one: no coupling to
// the hashid salt, and the value is already an int64 in hand.
//
// Three independent dimensions vary per card, because one is not enough to stop
// a column reading as a stack of identical boxes:
//
//	PadClass  vertical padding (14/22/30px) and a ragged left edge (0/10/20px)
//	GapClass  extra top offset (0/4/8/12px) and bottom gap (16/20/24/28px)
//
// All of it is a fixed set of CSS classes, so no inline style is needed and the
// CSP can stay style-src 'self'.

// PadClass returns one of nine classes, e.g. "p-1-2".
func PadClass(id int64) string {
	h := Mix64(uint64(id))
	return "p-" + strconv.FormatUint(h%3, 10) + "-" + strconv.FormatUint((h>>8)%3, 10)
}

// GapClass returns one of four classes, e.g. "g-2".
func GapClass(id int64) string {
	return "g-" + strconv.FormatUint((Mix64(uint64(id))>>16)%4, 10)
}
