package proxy

import (
	"context"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/metrics"
)

// statsInterval is how often the proxy logs its statistics.
const statsInterval = time.Minute

// connectionResults are the ways a connection can go, as counted by stats.
var connectionResults = []string{"proxied", "refused", "rejected", "dial_failed", "unproven"}

// stats counts what happened on one frontend since the start. Refused and rejected connections are only logged at
// debug level, so a flood can't flood the logs; these counts show them anyway.
type stats struct {
	proxy    string
	protocol string

	proxied atomic.Int64

	// refused are connections over a limit.
	refused atomic.Int64

	// rejected are connections without a whole ClientHello or request in time, or without a usable name.
	rejected   atomic.Int64
	dialFailed atomic.Int64

	// unproven are QUIC sessions whose client never answered the backend, such as ones with a faked address.
	unproven atomic.Int64

	// droppedDatagrams are datagrams a busy session couldn't take.
	droppedDatagrams atomic.Int64

	bytesFromClient atomic.Int64
	bytesToClient   atomic.Int64

	dials     atomic.Int64
	dialNanos atomic.Int64
}

// counters returns the counters that report logs, by name: the connectionResults and dropped_datagrams.
func (stats *stats) counters() map[string]*atomic.Int64 {
	return map[string]*atomic.Int64{
		"proxied":           &stats.proxied,
		"refused":           &stats.refused,
		"rejected":          &stats.rejected,
		"dial_failed":       &stats.dialFailed,
		"unproven":          &stats.unproven,
		"dropped_datagrams": &stats.droppedDatagrams,
	}
}

// sample returns value as a metrics sample, labeled with the proxy, the protocol and labels.
func (stats *stats) sample(value float64, labels ...string) metrics.Sample {
	return metrics.Sample{
		Labels: append([]string{"proxy", stats.proxy, "protocol", stats.protocol}, labels...),
		Value:  value,
	}
}

// report logs, every statsInterval until ctx ends, what happened in that interval and how many connections are
// open: one line per protocol, over all proxies.
func report(ctx context.Context, all []*stats, limits map[string]*limiter) {
	ticker := time.NewTicker(statsInterval)
	defer ticker.Stop()

	logged := slices.Concat(connectionResults, []string{"dropped_datagrams"})
	last := make(map[string]int64)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		for _, protocol := range []string{"tcp", "udp"} {
			attributes := []any{"protocol", protocol}

			for _, name := range logged {
				total := sum(all, protocol, name)
				attributes = append(attributes, name, total-last[protocol+name])
				last[protocol+name] = total
			}

			attributes = append(attributes, "open", limits[protocol].open())
			slog.Debug("connections in the last minute", attributes...)
		}
	}
}

// sum returns the counter called name, added up over the stats of protocol.
func sum(all []*stats, protocol, name string) int64 {
	var total int64

	for _, stats := range all {
		if stats.protocol == protocol {
			total += stats.counters()[name].Load()
		}
	}

	return total
}
