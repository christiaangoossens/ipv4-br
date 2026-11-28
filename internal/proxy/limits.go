package proxy

import (
	"net/netip"
	"sync"
)

// limiter caps the number of open connections, in total and per client address.
type limiter struct {
	mutex        sync.Mutex
	total        int
	perClient    map[netip.Addr]int
	maxTotal     int
	maxPerClient int
}

// newLimiter returns a limiter with room for maxTotal connections, and maxPerClient from one address.
func newLimiter(maxTotal, maxPerClient int) *limiter {
	return &limiter{
		perClient:    make(map[netip.Addr]int),
		maxTotal:     maxTotal,
		maxPerClient: maxPerClient,
	}
}

// acquire reserves a connection for client, or returns false when a limit is reached.
func (limits *limiter) acquire(client netip.Addr) bool {
	limits.mutex.Lock()
	defer limits.mutex.Unlock()

	if limits.total >= limits.maxTotal || limits.perClient[client] >= limits.maxPerClient {
		return false
	}

	limits.total++
	limits.perClient[client]++

	return true
}

// open returns the number of open connections.
func (limits *limiter) open() int {
	limits.mutex.Lock()
	defer limits.mutex.Unlock()

	return limits.total
}

// release frees a connection that acquire reserved for client.
func (limits *limiter) release(client netip.Addr) {
	limits.mutex.Lock()
	defer limits.mutex.Unlock()

	limits.total--
	limits.perClient[client]--

	if limits.perClient[client] == 0 {
		delete(limits.perClient, client)
	}
}
