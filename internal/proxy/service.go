package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// boundListener is one proxy's listener on one address and port.
type boundListener struct {
	proxy    *tcpProxy
	listener *net.TCPListener
}

// Run starts every configured proxy and serves until ctx ends. It fails when it can't listen on an address.
func Run(ctx context.Context, cfg *config.Config) error {
	listeners, err := listenAll(ctx, cfg)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup

	for _, bound := range listeners {
		wg.Go(func() { bound.proxy.serve(bound.listener) })
	}

	<-ctx.Done()

	closeAll(listeners)
	wg.Wait()

	return nil
}

// listenAll opens the listeners of every proxy. On an error, it closes the ones it already opened.
func listenAll(ctx context.Context, cfg *config.Config) ([]boundListener, error) {
	limits := newLimiter(cfg.Limits.MaxConnections, cfg.Limits.MaxPerClient)
	resolver := backend.NewResolver(cfg.Resolver)

	var listeners []boundListener

	for _, settings := range cfg.Proxies {
		proxy := newTCPProxy(cfg, settings, resolver, limits)

		for _, address := range settings.Listeners() {
			listener, err := listenTCP(ctx, address)
			if err != nil {
				closeAll(listeners)

				return nil, fmt.Errorf("proxy %s: %w", settings.Name, err)
			}

			slog.Info("listening", "proxy", settings.Name, "address", address)
			listeners = append(listeners, boundListener{proxy: proxy, listener: listener})
		}
	}

	return listeners, nil
}

// newTCPProxy builds the proxy for one config entry. The resolver and limits are shared by all proxies.
func newTCPProxy(cfg *config.Config, settings config.Proxy, resolver *net.Resolver, limits *limiter) *tcpProxy {
	return &tcpProxy{
		name: settings.Name,
		dialer: &backend.Dialer{
			Source:   cfg.ProxySource,
			Policy:   backend.NewPolicy(settings.Backends),
			Resolver: resolver,
		},
		hostnames:       settings.Hostnames,
		defaultHostname: settings.DefaultHostname,
		limits:          limits,
	}
}

// closeAll closes every listener.
func closeAll(listeners []boundListener) {
	for _, bound := range listeners {
		bound.listener.Close()
	}
}
