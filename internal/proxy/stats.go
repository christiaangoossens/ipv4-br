package proxy

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// statsInterval is how often the proxy logs its statistics.
const statsInterval = time.Minute

// stats counts what happened to connections since the last report. Refused and rejected connections are only
// logged at debug level, so a flood can't flood the logs; these counts show them anyway.
type stats struct {
	proxied atomic.Int64

	// refused are connections over a limit, for TCP and UDP.
	tcpRefused atomic.Int64
	udpRefused atomic.Int64

	// rejected are connections without a whole ClientHello or request in time, or without a usable name.
	rejected   atomic.Int64
	dialFailed atomic.Int64

	// unproven are QUIC sessions whose client never answered the backend, such as ones with a faked address.
	unproven atomic.Int64

	// droppedDatagrams are datagrams a busy session couldn't take.
	droppedDatagrams atomic.Int64
}

// counts are the statistics of the whole proxy.
var counts stats

// report logs the statistics and the open connections every statsInterval and starts them over, until ctx ends.
func (stats *stats) report(ctx context.Context, tcpLimits, udpLimits *limiter) {
	ticker := time.NewTicker(statsInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		slog.Info("connections in the last minute",
			"proxied", stats.proxied.Swap(0),
			"tcp_refused", stats.tcpRefused.Swap(0),
			"udp_refused", stats.udpRefused.Swap(0),
			"rejected", stats.rejected.Swap(0),
			"dial_failed", stats.dialFailed.Swap(0),
			"unproven", stats.unproven.Swap(0),
			"dropped_datagrams", stats.droppedDatagrams.Swap(0),
			"open_tcp", tcpLimits.open(),
			"open_udp", udpLimits.open(),
		)
	}
}
