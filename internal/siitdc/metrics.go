package siitdc

import (
	"github.com/christiaangoossens/ipv4-br/internal/metrics"
)

// registerMetrics registers the metrics of the translator: its stats, and the settings that limit it.
func registerMetrics(stats *stats, queues, mappings, maxPPS int) {
	metrics.Register("ipv4br_siit_packets_total",
		"Packets by direction and result: translated, icmp_error (answered with an ICMP error), spoofed (faked source), or dropped.",
		metrics.Counter, func() []metrics.Sample {
			var samples []metrics.Sample

			for result, counter := range stats.results() {
				for direction, name := range directionNames {
					if direction == int(unknownVersion) && result != "dropped" {
						continue
					}

					samples = append(samples, metrics.Sample{
						Labels: []string{"direction", name, "result", result},
						Value:  float64(counter[direction].Load()),
					})
				}
			}

			return samples
		})

	metrics.Register("ipv4br_siit_bytes_total", "Bytes of the translated packets, as they came in.", metrics.Counter, func() []metrics.Sample {
		return []metrics.Sample{
			{Labels: []string{"direction", directionNames[ipv4ToIPv6]}, Value: float64(stats.bytes[ipv4ToIPv6].Load())},
			{Labels: []string{"direction", directionNames[ipv6ToIPv4]}, Value: float64(stats.bytes[ipv6ToIPv4].Load())},
		}
	})

	metrics.Register("ipv4br_siit_over_max_pps_total", "Packets dropped because of max_pps.", metrics.Counter, func() []metrics.Sample {
		return []metrics.Sample{{Value: float64(stats.overMaxPPS.Load())}}
	})

	metrics.Register("ipv4br_siit_write_errors_total", "Packets the tun device didn't take, usually because its queue was full.", metrics.Counter, func() []metrics.Sample {
		return []metrics.Sample{{Value: float64(stats.writeErrors.Load())}}
	})

	metrics.Register("ipv4br_siit_queues", "Queues of the tun device in use, one per CPU.", metrics.Gauge, metrics.Value(float64(queues)))
	metrics.Register("ipv4br_siit_mappings", "Configured mappings.", metrics.Gauge, metrics.Value(float64(mappings)))
	metrics.Register("ipv4br_siit_max_pps", "The configured max_pps, or 0 for no limit.", metrics.Gauge, metrics.Value(float64(maxPPS)))
}
