package feed

import (
	"strconv"
	"strings"
	"testing"
)

func TestSkinIsDeterministic(t *testing.T) {
	for id := int64(1); id <= 300; id++ {
		a, b := SkinFor(id, 3), SkinFor(id, 3)
		if a != b {
			t.Fatalf("id %d is not deterministic: %+v != %+v", id, a, b)
		}
	}
}

func TestSkinCoversEveryDimension(t *testing.T) {
	papers := map[int]bool{}
	tilts := map[int]bool{}
	offs := map[int]bool{}
	taped := 0

	for id := int64(1); id <= 800; id++ {
		s := SkinFor(id, 0)
		papers[s.Paper] = true
		tilts[s.Tilt] = true
		offs[s.Off] = true
		if s.Taped {
			taped++
		}

		if s.Paper < 0 || s.Paper > 4 {
			t.Fatalf("id %d: paper %d out of range", id, s.Paper)
		}
		if s.Tilt < 1 || s.Tilt > 4 {
			t.Fatalf("id %d: tilt %d out of range", id, s.Tilt)
		}
		if s.Off < 0 || s.Off > 3 {
			t.Fatalf("id %d: off %d out of range", id, s.Off)
		}
	}

	if len(papers) != 5 {
		t.Errorf("papers covered = %v, want all 5", papers)
	}
	if len(tilts) != 4 {
		t.Errorf("tilts covered = %v, want all 4", tilts)
	}
	if len(offs) != 4 {
		t.Errorf("offsets covered = %v, want all 4", offs)
	}
	// One third, give or take: the tape must not be on everything or on nothing.
	if taped < 800/5 || taped > 800*2/5 {
		t.Errorf("taped %d of 800, want roughly a third", taped)
	}
}

func TestLeanAlternatesByRenderOrder(t *testing.T) {
	prev := 0
	for idx := 0; idx < 40; idx++ {
		s := SkinFor(42, idx)
		if s.Lean != 1 && s.Lean != -1 {
			t.Fatalf("idx %d: lean %d", idx, s.Lean)
		}
		if idx > 0 && s.Lean == prev {
			t.Fatalf("idx %d: lean did not alternate (%d)", idx, s.Lean)
		}
		prev = s.Lean
	}
	if SkinFor(42, 0).Lean != 1 {
		t.Error("first note should lean positive")
	}
	if SkinFor(42, 1).Lean != -1 {
		t.Error("second note should lean negative")
	}
}

func TestDelayOnlyForFirstTwelve(t *testing.T) {
	for idx := 0; idx < skinDelayMax; idx++ {
		if got := SkinFor(7, idx).Delay; got != idx {
			t.Fatalf("idx %d: delay %d", idx, got)
		}
	}
	for _, idx := range []int{skinDelayMax, 13, 40} {
		if got := SkinFor(7, idx).Delay; got != -1 {
			t.Fatalf("idx %d: delay %d, want -1 (no dly class)", idx, got)
		}
		if strings.Contains(SkinFor(7, idx).Class(), "dly-") {
			t.Fatalf("idx %d: class still contains dly", idx)
		}
	}
}

func TestClassString(t *testing.T) {
	s := Skin{Paper: 2, Tilt: 3, Off: 1, Taped: true, Lean: -1, Delay: 4}
	got := s.Class()
	want := "paper-2 tilt-3 off-1 lean-n dly-4 taped"
	if got != want {
		t.Fatalf("Class() = %q, want %q", got, want)
	}

	// Every token must be one of the five dimensions; a stray class would be a
	// silent no-op in CSS.
	valid := map[string]bool{}
	for _, tok := range strings.Fields(got) {
		name := tok
		if i := strings.LastIndexByte(tok, '-'); i >= 0 {
			name = tok[:i]
		}
		valid[name] = true
	}
	for name := range valid {
		switch name {
		case "paper", "tilt", "off", "lean", "dly", "taped":
		default:
			t.Fatalf("unexpected class prefix %q in %q", name, got)
		}
	}

	// A non-taped note with no delay.
	plain := Skin{Paper: 0, Tilt: 1, Off: 0, Lean: 1, Delay: -1}
	if plain.Class() != "paper-0 tilt-1 off-0 lean-p" {
		t.Fatalf("plain = %q", plain.Class())
	}
	_ = strconv.Itoa(0)
}

func TestClassForMatchesSkin(t *testing.T) {
	for id := int64(1); id <= 50; id++ {
		if ClassFor(id, 5) != SkinFor(id, 5).Class() {
			t.Fatalf("ClassFor diverges at id %d", id)
		}
	}
}
