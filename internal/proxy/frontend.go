package proxy

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// frontend is one configured proxy: what its listeners need to pick and reach a backend. TCP and UDP each get
// their own, with their own limits. The hostnames and defaultHostname settings are those of config.Proxy.
type frontend struct {
	name            string
	dialer          *backend.Dialer
	hostnames       []string
	defaultHostname string
	limits          *limiter
}

// newFrontend builds a frontend for one config entry. The resolver is shared by all of them, the limits by all
// frontends of one protocol.
func newFrontend(cfg *config.Config, settings config.Proxy, resolver *net.Resolver, limits *limiter) *frontend {
	var denied []netip.Prefix
	if cfg.SIIT != nil {
		denied = append(denied, cfg.SIIT.Prefix)
	}

	return &frontend{
		name: settings.Name,
		dialer: &backend.Dialer{
			Source:   cfg.ProxySource,
			Policy:   backend.NewPolicy(settings.Backends),
			Resolver: resolver,
			Denied:   denied,
		},
		hostnames:       settings.Hostnames,
		defaultHostname: settings.DefaultHostname,
		limits:          limits,
	}
}

// logDialError logs why connecting to the backend for name failed. Refusals by the policy and DNS errors are only
// logged at debug level, because anyone can cause them with a DNS record or a name of their own.
func logDialError(log *slog.Logger, name string, err error) {
	counts.dialFailed.Add(1)

	var dnsError *net.DNSError

	if errors.Is(err, backend.ErrDenied) || errors.Is(err, backend.ErrNotAllowed) || errors.As(err, &dnsError) {
		log.Debug("backend not allowed or not found", "hostname", name, "error", err)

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
