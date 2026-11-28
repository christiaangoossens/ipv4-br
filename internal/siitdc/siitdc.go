// Package siitdc runs an SIIT-DC Border Relay (RFC 7755): it translates packets between IPv4 and IPv6 without
// keeping state, so servers on IPv6 get their own IPv4 addresses.
package siitdc

import (
	"context"
	"log/slog"
	"os"
	"runtime"

	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// Run translates the packets on the configured tun device until ctx ends. Without a siit section, it does nothing.
func Run(ctx context.Context, cfg *config.Config) error {
	if cfg.SIIT == nil {
		slog.Info("no siit section in the config, not translating")
		<-ctx.Done()

		return nil
	}

	translatorConfig, err := cfg.SIIT.Translator()
	if err != nil {
		return err
	}

	relay, err := newRelay(translatorConfig, cfg.SIIT.MaxPPS)
	if err != nil {
		return err
	}

	// One queue per CPU this process may use, which follows the CPUQuota of the systemd unit.
	queues, err := openTun(cfg.SIIT.Tun, runtime.GOMAXPROCS(0))
	if err != nil {
		return err
	}

	go func() {
		<-ctx.Done()
		closeAll(queues)
	}()

	registerMetrics(&relay.stats, len(queues), len(translatorConfig.EAMTable), cfg.SIIT.MaxPPS)

	go relay.stats.report(ctx)

	slog.Info("translating", "tun", cfg.SIIT.Tun, "queues", len(queues), "prefix", cfg.SIIT.Prefix, "mappings", len(translatorConfig.EAMTable))

	return runQueues(relay, queues)
}

// runQueues runs relay on every queue at the same time, until one of them stops. Then it stops the others too.
func runQueues(relay *relay, queues []*os.File) error {
	stopped := make(chan error, len(queues))

	for _, queue := range queues {
		go func() { stopped <- relay.run(queue) }()
	}

	err := <-stopped
	closeAll(queues)

	for range len(queues) - 1 {
		<-stopped
	}

	return err
}
