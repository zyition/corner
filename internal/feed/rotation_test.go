package feed

import (
	"testing"
	"time"
)

func TestWindowIsStableWithinBucket(t *testing.T) {
	// Aligned to a bucket start, otherwise "inside the bucket" is a lie.
	base := time.Unix(1_700_000_000, 0).Truncate(6 * time.Hour)
	w := WindowAt(base)

	for _, delta := range []time.Duration{0, time.Second, 3 * time.Hour, 6*time.Hour - time.Second} {
		got := WindowAt(base.Add(delta))
		if got != w {
			t.Fatalf("window changed inside the bucket at +%v: %+v != %+v", delta, got, w)
		}
	}

	next := WindowAt(base.Add(6 * time.Hour))
	if next.Bucket != w.Bucket+1 {
		t.Fatalf("bucket did not advance: %d -> %d", w.Bucket, next.Bucket)
	}
	if next.Cut24h <= w.Cut24h {
		t.Fatalf("cutoffs did not advance")
	}
}

func TestPageDiffersAcrossBuckets(t *testing.T) {
	// Four consecutive buckets must not all land on the same page: that is the
	// entire visible effect of the rotation.
	base := time.Unix(1_700_000_000, 0).Truncate(6 * time.Hour)
	seen := map[int]bool{}
	for i := 0; i < homePages; i++ {
		seen[WindowAt(base.Add(time.Duration(i)*6*time.Hour)).Page] = true
	}
	if len(seen) < 3 {
		t.Fatalf("only %d distinct pages across %d buckets: %v", len(seen), homePages, seen)
	}
}

func TestPageIsNotRawModulo(t *testing.T) {
	// A raw bucket%4 cycles 0,1,2,3 forever. Mix64 must not.
	base := time.Unix(1_700_000_000, 0).Truncate(6 * time.Hour)
	strict := true
	for i := 1; i < 8; i++ {
		prev := WindowAt(base.Add(time.Duration(i-1) * 6 * time.Hour)).Page
		cur := WindowAt(base.Add(time.Duration(i) * 6 * time.Hour)).Page
		if cur != (prev+1)%homePages {
			strict = false
			break
		}
	}
	if strict {
		t.Fatal("rotation looks like bucket%4; Mix64 is not being applied")
	}
}

func TestWithTotal(t *testing.T) {
	cases := []struct {
		total, page, wantOffset int
	}{
		{0, 0, 0},
		{0, 3, 0},
		{1, 3, 0},
		{11, 2, 0},
		{12, 3, 0},
		{13, 3, 1},
		{24, 1, 12},
		{47, 3, 35},
		{48, 3, 36},
		{49, 3, 36},
		{1000, 2, 24},
	}
	for _, c := range cases {
		w := Window{Page: c.page}
		w.WithTotal(c.total)
		if w.Offset != c.wantOffset {
			t.Errorf("total=%d page=%d: offset=%d want %d", c.total, c.page, w.Offset, c.wantOffset)
		}
		if w.Offset < 0 || (c.total >= HomeSize && w.Offset > c.total-HomeSize) {
			t.Errorf("total=%d page=%d: offset %d out of range", c.total, c.page, w.Offset)
		}
	}
}

func TestMix64Golden(t *testing.T) {
	// Frozen values: if these change, every user's card padding changes and the
	// six-hour rotation history is invalidated. Treat as a wire format.
	cases := map[uint64]uint64{
		0:          0xE220A8397B1DCDAF,
		1:          0x910A2DEC89025CC1,
		1000:       0x3C1EBA8B4DCCC148,
		1700000000: 0xA76502EDAC24141D,
	}
	for in, want := range cases {
		if got := Mix64(in); got != want {
			t.Errorf("Mix64(%d) = %#x, want %#x", in, got, want)
		}
	}
}
