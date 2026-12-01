// Package ids maps internal autoincrement ids to the public, opaque strings the
// site shows. The mapping is obfuscation, not a security boundary (SPEC §Public
// ID): the salt is frozen because changing it invalidates every permalink.
package ids

import (
	"fmt"

	"github.com/speps/go-hashids/v2"
)

// MinSaltLen is enforced here as well as at boot: the salt is the only thing
// standing between "sequential ids" and "readable history", and a short one is
// a footgun that should not survive a code review.
const MinSaltLen = 8

// Codec encodes and decodes public post ids.
type Codec struct {
	h *hashids.HashID
}

// New builds a Codec. The salt must be stable for the life of the database.
func New(salt string) (*Codec, error) {
	if len(salt) < MinSaltLen {
		return nil, fmt.Errorf("ids: salt must be at least %d characters", MinSaltLen)
	}
	h, err := hashids.NewWithData(&hashids.HashIDData{
		Alphabet:  hashids.DefaultAlphabet,
		MinLength: 6,
		Salt:      salt,
	})
	if err != nil {
		return nil, fmt.Errorf("ids: %w", err)
	}
	return &Codec{h: h}, nil
}

// Encode turns an internal id into its public string.
func (c *Codec) Encode(id int64) string {
	s, err := c.h.EncodeInt64([]int64{id})
	if err != nil {
		// The only failure mode is a negative id, which cannot come from this
		// schema. Panicking beats emitting a colliding empty string.
		panic(fmt.Sprintf("ids: encode %d: %v", id, err))
	}
	return s
}

// Decode is the inverse. ok is false for anything that is not exactly one
// positive id, so callers can treat "garbage" and "no such post" identically.
func (c *Codec) Decode(s string) (id int64, ok bool) {
	if s == "" {
		return 0, false
	}
	got, err := c.h.DecodeInt64WithError(s)
	if err != nil || len(got) != 1 || got[0] <= 0 {
		return 0, false
	}
	return got[0], true
}
