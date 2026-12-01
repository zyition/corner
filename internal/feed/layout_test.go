package feed

import "testing"

func TestLayoutClassesAreDeterministicAndInRange(t *testing.T) {
	seenPad := map[string]bool{}
	seenGap := map[string]bool{}

	for id := int64(1); id <= 500; id++ {
		pad, gap := PadClass(id), GapClass(id)
		if pad != PadClass(id) || gap != GapClass(id) {
			t.Fatalf("id %d is not deterministic", id)
		}
		if len(pad) != 5 || pad[0] != 'p' || pad[1] != '-' || pad[3] != '-' {
			t.Fatalf("id %d: bad pad class %q", id, pad)
		}
		if len(gap) != 3 || gap[0] != 'g' || gap[1] != '-' {
			t.Fatalf("id %d: bad gap class %q", id, gap)
		}
		seenPad[pad] = true
		seenGap[gap] = true
	}

	if len(seenPad) != 9 {
		t.Fatalf("expected all 9 padding classes over 500 ids, got %d: %v", len(seenPad), seenPad)
	}
	if len(seenGap) != 3 {
		t.Fatalf("expected all 3 gap classes, got %d: %v", len(seenGap), seenGap)
	}
}

func TestLayoutIsNotSequential(t *testing.T) {
	// id%3 would produce a visible diagonal stripe down the page.
	if PadClass(1) == PadClass(2) && PadClass(2) == PadClass(3) && PadClass(3) == PadClass(4) {
		t.Fatal("padding classes do not vary across consecutive ids")
	}
}
