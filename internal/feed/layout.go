package feed

import "strconv"

// Card layout is derived from the internal id, not the public one: no coupling
// to the hashid salt, and the value is already an int64 in hand.
//
// The numbers are deliberately tiny (0/2/4 px) — SPEC §Theme asks for spacing
// that stops the cards reading as an auto-generated grid, not for a layout that
// looks broken.

// PadClass returns one of nine padding classes, e.g. "p-1-2".
func PadClass(id int64) string {
	h := Mix64(uint64(id))
	y := h % 3
	x := (h >> 8) % 3
	return "p-" + strconv.FormatUint(y, 10) + "-" + strconv.FormatUint(x, 10)
}

// GapClass returns one of three bottom-margin classes, e.g. "g-1".
func GapClass(id int64) string {
	return "g-" + strconv.FormatUint((Mix64(uint64(id))>>16)%3, 10)
}
