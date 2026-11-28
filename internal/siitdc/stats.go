package siitdc

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// statsInterval is how often the translator logs its statistics.
const statsInterval = time.Minute

// stats counts the packets since the last report. Dropped packets aren't logged one by one, so a flood can't flood
// the logs; these counts show them anyway.
type stats struct {
	translated atomic.Int64
	icmpErrors atomic.Int64

	// spoofed are packets from a mapped IPv4 address, or from the SIIT prefix.
	spoofed atomic.Int64

	// dropped are packets go-siit can't translate, and ICMP errors over their limit.
	dropped atomic.Int64

	overMaxPPS  atomic.Int64
	writeErrors atomic.Int64
}

// report logs the statistics every statsInterval and starts them over, until ctx ends.
func (stats *stats) report(ctx context.Context) {
	ticker := time.NewTicker(statsInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		slog.Info("packets in the last minute",
			"translated", stats.translated.Swap(0),
			"icmp_errors", stats.icmpErrors.Swap(0),
			"spoofed", stats.spoofed.Swap(0),
			"dropped", stats.dropped.Swap(0),
			"over_max_pps", stats.overMaxPPS.Swap(0),
			"write_errors", stats.writeErrors.Swap(0),
		)
	}
}
