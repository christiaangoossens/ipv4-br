package siitdc

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// statsInterval is how often the translator logs its statistics.
const statsInterval = time.Minute

// direction is the index of a direction in the counters of stats.
type direction int

const (
	ipv4ToIPv6 direction = iota
	ipv6ToIPv4
	unknownVersion
)

// directionNames are the names of the directions, as metric labels.
var directionNames = [...]string{"ipv4_to_ipv6", "ipv6_to_ipv4", "unknown"}

// counter counts packets per direction. Only dropped packets have an unknown direction: not IPv4 or IPv6 at all.
type counter [len(directionNames)]atomic.Int64

// total returns the count over all directions.
func (counter *counter) total() int64 {
	var total int64
	for i := range counter {
		total += counter[i].Load()
	}

	return total
}

// stats counts the packets since the start. Dropped packets aren't logged one by one, so a flood can't flood the
// logs; these counts show them anyway.
type stats struct {
	translated counter
	icmpErrors counter

	// spoofed are packets from a mapped IPv4 address, or from the SIIT prefix.
	spoofed counter

	// dropped are packets go-siit can't translate, and ICMP errors over their limit.
	dropped counter

	// bytes are the bytes of the translated packets, as they came in.
	bytes counter

	overMaxPPS  atomic.Int64
	writeErrors atomic.Int64
}

// results returns the packet counters by result, as metric labels.
func (stats *stats) results() map[string]*counter {
	return map[string]*counter{
		"translated": &stats.translated,
		"icmp_error": &stats.icmpErrors,
		"spoofed":    &stats.spoofed,
		"dropped":    &stats.dropped,
	}
}

// report logs, every statsInterval until ctx ends, what happened to the packets in that interval.
func (stats *stats) report(ctx context.Context) {
	ticker := time.NewTicker(statsInterval)
	defer ticker.Stop()

	var last [6]int64

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		now := [6]int64{
			stats.translated.total(),
			stats.icmpErrors.total(),
			stats.spoofed.total(),
			stats.dropped.total(),
			stats.overMaxPPS.Load(),
			stats.writeErrors.Load(),
		}

		slog.Debug("packets in the last minute",
			"translated", now[0]-last[0],
			"icmp_errors", now[1]-last[1],
			"spoofed", now[2]-last[2],
			"dropped", now[3]-last[3],
			"over_max_pps", now[4]-last[4],
			"write_errors", now[5]-last[5],
		)

		last = now
	}
}
