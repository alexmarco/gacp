package protocol

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"sync"
	"time"
)

// IDGenerator produces UUIDv7 identifiers (RFC 9562) that are strictly
// increasing within the generator, using the 12-bit rand_a field as a
// sub-millisecond counter.
type IDGenerator struct {
	mu          sync.Mutex
	now         func() time.Time
	lastMillis  uint64
	lastCounter uint16
}

// NewIDGenerator returns a generator that uses the wall clock.
func NewIDGenerator() *IDGenerator {
	return &IDGenerator{now: time.Now}
}

const maxCounter = 0x0FFF

// New returns the next identifier in its canonical lowercase form.
func (g *IDGenerator) New() string {
	var random [10]byte
	if _, err := rand.Read(random[:]); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}

	g.mu.Lock()
	millis := uint64(g.now().UnixMilli())
	var counter uint16
	switch {
	case millis > g.lastMillis:
		// Start each millisecond at a random point in the lower half of the
		// counter space so there is room to increment.
		counter = binary.BigEndian.Uint16(random[8:10]) & (maxCounter >> 1)
	case g.lastCounter < maxCounter:
		millis = g.lastMillis
		counter = g.lastCounter + 1
	default:
		// Counter exhausted, or the clock went backwards: borrow the next
		// millisecond to keep identifiers increasing.
		millis = g.lastMillis + 1
		counter = 0
	}
	g.lastMillis, g.lastCounter = millis, counter
	g.mu.Unlock()

	var id [16]byte
	id[0] = byte(millis >> 40)
	id[1] = byte(millis >> 32)
	id[2] = byte(millis >> 24)
	id[3] = byte(millis >> 16)
	id[4] = byte(millis >> 8)
	id[5] = byte(millis)
	id[6] = 0x70 | byte(counter>>8)
	id[7] = byte(counter)
	copy(id[8:], random[:8])
	id[8] = 0x80 | (id[8] & 0x3F)

	return format(id)
}

func format(id [16]byte) string {
	var out [36]byte
	hex.Encode(out[0:8], id[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], id[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], id[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], id[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], id[10:16])
	return string(out[:])
}
