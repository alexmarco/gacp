package protocol

import (
	"strconv"
	"testing"
	"time"
)

func timestampOf(t *testing.T, id string) int64 {
	t.Helper()
	millis, err := strconv.ParseInt(id[0:8]+id[9:13], 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	return millis
}

func TestIDGeneratorFormatAndOrder(t *testing.T) {
	generator := NewIDGenerator()
	previous := ""
	for range 10000 {
		id := generator.New()
		if !ValidMessageID(id) {
			t.Fatalf("%q does not match the UUIDv7 pattern", id)
		}
		if id <= previous {
			t.Fatalf("ids are not increasing: %q after %q", id, previous)
		}
		previous = id
	}
}

func TestIDGeneratorEmbedsTimestamp(t *testing.T) {
	fixed := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	generator := &IDGenerator{now: func() time.Time { return fixed }}
	if got, want := timestampOf(t, generator.New()), fixed.UnixMilli(); got != want {
		t.Errorf("timestamp %d, want %d", got, want)
	}
}

func TestIDGeneratorStaysOrderedWhenClockStallsOrGoesBack(t *testing.T) {
	current := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	generator := &IDGenerator{now: func() time.Time { return current }}
	previous := generator.New()
	// More ids than the 12-bit counter holds within one millisecond.
	for range maxCounter + 10 {
		id := generator.New()
		if id <= previous {
			t.Fatalf("ids are not increasing with a stalled clock: %q after %q", id, previous)
		}
		previous = id
	}
	current = current.Add(-time.Second)
	if id := generator.New(); id <= previous {
		t.Fatalf("ids are not increasing after the clock went back: %q after %q", id, previous)
	}
}
