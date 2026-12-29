// Package visitor computes anonymous, daily-rotating visitor identifiers.
//
// The id is a hash of a secret daily salt, the site id, the client IP and the
// user agent. The salt is replaced every UTC day and the previous one deleted,
// so the same person cannot be linked across days and the IP can never be
// recovered from stored data.
package visitor

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"sync"
	"time"
)

// SaltSource provides the salt for a given day (YYYY-MM-DD).
type SaltSource interface {
	SaltForDay(ctx context.Context, day string) ([]byte, error)
}

// Hasher computes visitor ids, caching the current day's salt.
type Hasher struct {
	src SaltSource
	now func() time.Time

	mu   sync.Mutex
	day  string
	salt []byte
}

// NewHasher returns a Hasher backed by src.
func NewHasher(src SaltSource) *Hasher {
	return &Hasher{src: src, now: time.Now}
}

// ID returns the visitor id for the given site, IP and user agent.
func (h *Hasher) ID(ctx context.Context, siteID, ip, userAgent string) (int64, error) {
	salt, err := h.currentSalt(ctx)
	if err != nil {
		return 0, err
	}
	hash := sha256.New()
	hash.Write(salt)
	for _, part := range []string{siteID, ip, userAgent} {
		hash.Write([]byte(part))
		hash.Write([]byte{0})
	}
	sum := hash.Sum(nil)
	// The top bit is dropped so the id is a non-negative int64.
	return int64(binary.BigEndian.Uint64(sum[:8]) >> 1), nil
}

func (h *Hasher) currentSalt(ctx context.Context) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// The day is read under the lock, and the day before the cached one keeps
	// the cached salt, so a request racing midnight cannot move the salt back
	// to yesterday's. A cached day further ahead came from a wrong clock.
	now := h.now().UTC()
	day := now.Format(time.DateOnly)
	nextDay := now.AddDate(0, 0, 1).Format(time.DateOnly)
	if h.day == day || h.day == nextDay {
		return h.salt, nil
	}
	salt, err := h.src.SaltForDay(ctx, day)
	if err != nil {
		return nil, err
	}
	h.day = day
	h.salt = salt
	return salt, nil
}
