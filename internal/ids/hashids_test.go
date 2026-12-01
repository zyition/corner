package ids

import "testing"

func TestRoundTrip(t *testing.T) {
	c, err := New("test-salt-1234")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for id := int64(1); id <= 200_000; id++ {
		s := c.Encode(id)
		if len(s) < 6 {
			t.Fatalf("Encode(%d) = %q, shorter than MinLength", id, s)
		}
		got, ok := c.Decode(s)
		if !ok || got != id {
			t.Fatalf("Decode(Encode(%d)) = %d, %v", id, got, ok)
		}
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	c, _ := New("test-salt-1234")
	for _, s := range []string{"", "!!!!", "zzzzzzzzzzzzzzzzzzzz", "0", "-1"} {
		if _, ok := c.Decode(s); ok {
			t.Errorf("Decode(%q) succeeded, want failure", s)
		}
	}
}

func TestSaltMatters(t *testing.T) {
	a, _ := New("salt-aaaaaaaa")
	b, _ := New("salt-bbbbbbbb")

	s := a.Encode(42)
	if s == b.Encode(42) {
		t.Fatal("two salts produced the same id")
	}
	if _, ok := b.Decode(s); ok {
		t.Fatal("id from salt A decoded with salt B")
	}
}

func TestSaltTooShort(t *testing.T) {
	if _, err := New("short"); err == nil {
		t.Fatal("New accepted a short salt")
	}
}
