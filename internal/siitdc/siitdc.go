// Package siitdc runs an SIIT-DC Border Relay (RFC 7755): it translates packets between IPv4 and IPv6 without
// keeping state, so servers on IPv6 get their own IPv4 addresses.
package siitdc

import (
	"context"
	"log/slog"

	"github.com/christiaangoossens/go-siit"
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

	translator, err := siit.NewTranslator(translatorConfig)
	if err != nil {
		return err
	}

	tun, err := openTun(cfg.SIIT.Tun)
	if err != nil {
		return err
	}

	go func() {
		<-ctx.Done()
		tun.Close()
	}()

	slog.Info("translating", "tun", cfg.SIIT.Tun, "prefix", cfg.SIIT.Prefix, "mappings", len(translatorConfig.EAMTable))

	return relay(tun, translator, &rateLimit{max: cfg.SIIT.MaxPPS})
}
