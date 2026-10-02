package backend

import (
	"context"
	"net"
	"net/netip"
	"strings"
)

// NewResolver returns a resolver that asks server, or the system resolver when server is the zero value.
// Use a server without DNS64: synthesized AAAA records point into a NAT64 prefix, which the policy must deny.
// Entries in /etc/hosts still apply.
func NewResolver(server netip.AddrPort) *net.Resolver {
	if !server.IsValid() {
		return net.DefaultResolver
	}

	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer

			return dialer.DialContext(ctx, network, server.String())
		},
	}
}

// fullyQualified adds the root dot to hostname, so resolv.conf search domains never apply to a client's
// server name. IP literals are returned unchanged.
func fullyQualified(hostname string) string {
	if _, err := netip.ParseAddr(hostname); err == nil {
		return hostname
	}

	if strings.HasSuffix(hostname, ".") {
		return hostname
	}

	return hostname + "."
}
