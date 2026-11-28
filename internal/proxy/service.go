package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// listener is an open socket of a frontend.
type listener interface {
	serve()
	Close() error
}

// Run starts every configured proxy and serves until ctx ends. It fails when it can't listen on an address.
func Run(ctx context.Context, cfg *config.Config) error {
	// UDP has its own limits: faked source addresses can fill them, but must not lock out TCP clients.
	tcpLimits := newLimiter(cfg.Limits.MaxConnections, cfg.Limits.MaxPerClient)
	udpLimits := newLimiter(cfg.Limits.MaxConnections, cfg.Limits.MaxPerClient)

	listeners, err := listenAll(ctx, cfg, tcpLimits, udpLimits)
	if err != nil {
		return err
	}

	go counts.report(ctx, tcpLimits, udpLimits)

	var wg sync.WaitGroup

	for _, listener := range listeners {
		wg.Go(listener.serve)
	}

	<-ctx.Done()

	closeAll(listeners)
	wg.Wait()

	return nil
}

// listenAll opens the listeners of every proxy, with tcpLimits for TCP and udpLimits for UDP. On an error, it
// closes the ones it already opened.
func listenAll(ctx context.Context, cfg *config.Config, tcpLimits, udpLimits *limiter) ([]listener, error) {
	resolver := backend.NewResolver(cfg.Resolver)

	var listeners []listener

	for _, settings := range cfg.Proxies {
		tcpFrontend := newFrontend(cfg, settings, resolver, tcpLimits)
		udpFrontend := newFrontend(cfg, settings, resolver, udpLimits)

		opened, err := listenFrontend(ctx, tcpFrontend, udpFrontend, settings)
		listeners = append(listeners, opened...)

		if err != nil {
			closeAll(listeners)

			return nil, fmt.Errorf("proxy %s: %w", settings.Name, err)
		}
	}

	return listeners, nil
}

// listenFrontend opens the listeners of one proxy, with tcpFrontend for TCP and udpFrontend for UDP. On an error,
// it returns the ones it opened.
func listenFrontend(ctx context.Context, tcpFrontend, udpFrontend *frontend, settings config.Proxy) ([]listener, error) {
	var listeners []listener

	for _, address := range settings.TLSListeners() {
		tcp, err := listenTCP(ctx, address)
		if err != nil {
			return listeners, err
		}

		slog.Info("listening", "proxy", tcpFrontend.name, "protocol", "tls", "address", address)
		listeners = append(listeners, &tcpListener{tcp, tcpFrontend, false})
	}

	for _, address := range settings.HTTPListeners() {
		tcp, err := listenTCP(ctx, address)
		if err != nil {
			return listeners, err
		}

		slog.Info("listening", "proxy", tcpFrontend.name, "protocol", "http", "address", address)
		listeners = append(listeners, &tcpListener{tcp, tcpFrontend, true})
	}

	for _, address := range settings.UDPListeners() {
		udp, err := listenUDP(ctx, address)
		if err != nil {
			return listeners, err
		}

		slog.Info("listening", "proxy", udpFrontend.name, "protocol", "quic+dtls", "address", address)
		listeners = append(listeners, newUDPListener(udpFrontend, udp))
	}

	return listeners, nil
}

// closeAll closes every listener.
func closeAll(listeners []listener) {
	for _, listener := range listeners {
		listener.Close()
	}
}
