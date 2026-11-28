// Command ipv4-br is the IPv4 Border Relay for IPv6-only networks.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"

	"github.com/christiaangoossens/ipv4-br/internal/config"
	"github.com/christiaangoossens/ipv4-br/internal/metrics"
	"github.com/christiaangoossens/ipv4-br/internal/proxy"
	"github.com/christiaangoossens/ipv4-br/internal/siitdc"
)

// service is one part of ipv4-br that -run can select. It returns nil once ctx ends, or an error when it fails.
type service func(ctx context.Context, cfg *config.Config) error

// services lists every part by name.
var services = map[string]service{
	"proxy": proxy.Run,
	"siit":  siitdc.Run,
}

func main() {
	configPath := flag.String("config", "/etc/ipv4-br/config.yaml", "path to the config file")
	run := flag.String("run", "all", "what to run: all, or one service name")
	logLevel := flag.String("log-level", "info", "minimum log level: debug, info, warn or error")
	metricsAddress := flag.String("metrics", "", "address to serve Prometheus metrics on at /metrics, such as [::1]:10081; off when empty")
	flag.Parse()

	if err := setupLogging(*logLevel); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("loading config", "error", err)
		os.Exit(1)
	}

	selected, err := selectServices(*run)
	if err != nil {
		slog.Error("selecting services", "error", err)
		os.Exit(2)
	}

	if *metricsAddress != "" {
		selected["metrics"] = func(ctx context.Context, _ *config.Config) error {
			return metrics.Serve(ctx, *metricsAddress)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := runServices(ctx, cfg, selected); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

// setupLogging sends logs at level and above to stderr, where systemd collects them.
func setupLogging(level string) error {
	var minimum slog.Level
	if err := minimum.UnmarshalText([]byte(level)); err != nil {
		return fmt.Errorf("-log-level: %w", err)
	}

	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: minimum})
	slog.SetDefault(slog.New(handler))

	return nil
}

// selectServices returns the services that the -run flag names: all of them, or one by name. The caller may add
// to the map it returns.
func selectServices(run string) (map[string]service, error) {
	if run == "all" {
		return maps.Clone(services), nil
	}

	selected, found := services[run]
	if !found {
		return nil, fmt.Errorf("unknown service %q, available: %v", run, slices.Sorted(maps.Keys(services)))
	}

	return map[string]service{run: selected}, nil
}

// runServices runs the selected services side by side. The first failure stops all of them.
func runServices(ctx context.Context, cfg *config.Config, selected map[string]service) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg          sync.WaitGroup
		failureOnce sync.Once
		failure     error
	)

	for name, run := range selected {
		wg.Go(func() {
			slog.Info("starting", "service", name)

			if err := run(ctx, cfg); err != nil {
				failureOnce.Do(func() { failure = fmt.Errorf("%s: %w", name, err) })
				cancel()
			}
		})
	}

	wg.Wait()

	return failure
}
