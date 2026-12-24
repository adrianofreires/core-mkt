package sdk

import (
	"crypto/rand"
	"encoding/hex"
	"sync/atomic"
	"time"
)

// NewID returns a UUIDv7, which every record uses as its primary key (ADR-02). IDs of later records
// are greater, also when one process creates several in the same millisecond: 12 bits hold the fraction
// of the millisecond (RFC 9562, section 6.2, method 3), about 244 nanoseconds each.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // It never fails: the program stops instead.
	tick := nextTick()
	for i := range 6 {
		b[i] = byte(tick >> (52 - 8*i))
	}
	b[6] = byte(tick>>8)&0x0f | 0x70
	b[7] = byte(tick)
	b[8] = b[8]&0x3f | 0x80
	id := hex.EncodeToString(b[:])

	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
}

var lastTick atomic.Uint64

// nextTick returns the time in 4096ths of a millisecond, always later than the one before.
func nextTick() uint64 {
	for {
		now, last := time.Now(), lastTick.Load()
		tick := uint64(now.UnixMilli())<<12 | uint64(now.Nanosecond()%1e6)<<12/1e6
		if tick <= last {
			tick = last + 1
		}
		if lastTick.CompareAndSwap(last, tick) {
			return tick
		}
	}
}

// IsID reports whether a text has the form of an ID, such as one that came in an address.
func IsID(text string) bool {
	if len(text) != 36 {
		return false
	}
	for i := range len(text) {
		c := text[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}

	return true
}
