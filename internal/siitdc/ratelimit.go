package siitdc

import (
	"sync"
	"time"
)

// rateLimit allows max packets per second, or any number when max is 0. It is safe for concurrent use, so all
// tun queues share one limit.
type rateLimit struct {
	max int

	mutex  sync.Mutex
	second time.Time
	count  int
}

// allow reports whether a packet at now fits in the limit.
func (limit *rateLimit) allow(now time.Time) bool {
	if limit.max == 0 {
		return true
	}

	limit.mutex.Lock()
	defer limit.mutex.Unlock()

	if now.Sub(limit.second) >= time.Second {
		limit.second = now
		limit.count = 0
	}

	limit.count++

	return limit.count <= limit.max
}
