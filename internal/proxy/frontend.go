package proxy

import (
	"errors"
	"log/slog"
	"net"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// frontend is one configured proxy: what its TCP and UDP listeners share to pick and reach a backend. The
// hostnames and defaultHostname settings are those of config.Proxy.
type frontend struct {
	name            string
	dialer          *backend.Dialer
	hostnames       []string
	defaultHostname string
	limits          *limiter
}

// newFrontend builds the frontend for one config entry. The resolver and limits are shared by all of them.
func newFrontend(cfg *config.Config, settings config.Proxy, resolver *net.Resolver, limits *limiter) *frontend {
	return &frontend{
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

// logDialError logs why connecting to the backend for name failed. Refusals by the policy are only logged at
// debug level, because anyone can cause them with a DNS record.
func logDialError(log *slog.Logger, name string, err error) {
	if errors.Is(err, backend.ErrDenied) || errors.Is(err, backend.ErrNotAllowed) {
		log.Debug("backend not allowed", "hostname", name, "error", err)

		return
	}

	log.Info("connecting to backend", "hostname", name, "error", err)
}

// recoverPanic logs a panic in a connection handler, so one bad connection never stops the whole proxy.
func recoverPanic(proxyName string) {
	if recovered := recover(); recovered != nil {
		slog.Error("panic while handling a connection", "proxy", proxyName, "panic", recovered)
	}
}
