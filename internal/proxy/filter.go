package proxy

import (
	"cmp"

	"github.com/christiaangoossens/ipv4-br/internal/hostname"
)

// backendHostname picks the name to connect to: the client's server name, or the default hostname when the
// client sent none. It returns false when there is no name, when it is not allowed, or when it is not a
// hostname at all, such as an IP address (RFC 6066 Section 3 forbids those in SNI).
func (frontend *frontend) backendHostname(serverName string) (string, bool) {
	if serverName != "" && hostname.Check(serverName) != nil {
		return "", false
	}

	name := cmp.Or(serverName, frontend.defaultHostname)
	if name == "" || !hostname.Match(name, frontend.hostnames) {
		return "", false
	}

	return name, true
}
