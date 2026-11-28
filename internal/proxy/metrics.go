package proxy

import (
	"github.com/christiaangoossens/ipv4-br/internal/metrics"
)

// registerMetrics registers the metrics of the proxy, from the stats of every frontend and the limits per protocol.
func registerMetrics(all []*stats, limits map[string]*limiter, maxConnections int) {
	metrics.Register("ipv4br_proxy_connections_total",
		"Connections by result: proxied, refused (over a limit), rejected (no usable name in time), dial_failed, or unproven (a QUIC client that never answered the backend).",
		metrics.Counter, collect(all, func(stats *stats) []metrics.Sample {
			counters := stats.counters()

			var samples []metrics.Sample
			for _, result := range connectionResults {
				samples = append(samples, stats.sample(float64(counters[result].Load()), "result", result))
			}

			return samples
		}))

	metrics.Register("ipv4br_proxy_bytes_total", "Bytes passed on, from the client to the backend or back.",
		metrics.Counter, collect(all, func(stats *stats) []metrics.Sample {
			return []metrics.Sample{
				stats.sample(float64(stats.bytesFromClient.Load()), "direction", "from_client"),
				stats.sample(float64(stats.bytesToClient.Load()), "direction", "to_client"),
			}
		}))

	metrics.Register("ipv4br_proxy_backend_dials_total", "Attempts to connect to a backend, including the DNS lookup.",
		metrics.Counter, collect(all, func(stats *stats) []metrics.Sample {
			return []metrics.Sample{stats.sample(float64(stats.dials.Load()))}
		}))

	metrics.Register("ipv4br_proxy_backend_dial_seconds_total",
		"Time spent connecting to backends, including the DNS lookup. Divide by ipv4br_proxy_backend_dials_total for the average.",
		metrics.Counter, collect(all, func(stats *stats) []metrics.Sample {
			return []metrics.Sample{stats.sample(float64(stats.dialNanos.Load()) / 1e9)}
		}))

	metrics.Register("ipv4br_proxy_dropped_datagrams_total", "Datagrams dropped because their session couldn't keep up.",
		metrics.Counter, collect(all, func(stats *stats) []metrics.Sample {
			if stats.protocol != "udp" {
				return nil
			}

			return []metrics.Sample{stats.sample(float64(stats.droppedDatagrams.Load()))}
		}))

	metrics.Register("ipv4br_proxy_open_connections", "Open connections over all proxies.", metrics.Gauge, func() []metrics.Sample {
		var samples []metrics.Sample
		for protocol, limiter := range limits {
			samples = append(samples, metrics.Sample{Labels: []string{"protocol", protocol}, Value: float64(limiter.open())})
		}

		return samples
	})

	metrics.Register("ipv4br_proxy_max_connections", "The limit on open connections, for TCP and UDP each.", metrics.Gauge, metrics.Value(float64(maxConnections)))
}

// collect returns a collector that calls samples for the stats of every frontend.
func collect(all []*stats, samples func(*stats) []metrics.Sample) func() []metrics.Sample {
	return func() []metrics.Sample {
		var collected []metrics.Sample
		for _, stats := range all {
			collected = append(collected, samples(stats)...)
		}

		return collected
	}
}
