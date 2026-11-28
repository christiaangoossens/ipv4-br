package proxy

import (
	"crypto/tls"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
)

// startTCP serves frontend on a loopback TCP port, for HTTP or TLS, and returns the address it listens on.
func startTCP(t *testing.T, frontend *frontend, http bool) string {
	t.Helper()

	listener, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	t.Cleanup(func() { listener.Close() })

	go (&tcpListener{listener, frontend, http}).serve()

	return listener.Addr().String()
}

// newTestFrontend returns a frontend that only allows names below example.com.
func newTestFrontend() *frontend {
	return &frontend{
		name: "test",
		dialer: &backend.Dialer{
			Source: netip.MustParsePrefix("64:ff9b:1:6449:6:2001::/96"),
			Policy: backend.NewPolicy([]netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}),
		},
		hostnames: []string{"*.example.com"},
		limits:    newLimiter(10, 10),
	}
}

func TestTCPRefusesClients(t *testing.T) {
	noRoom := newTestFrontend()
	noRoom.limits = newLimiter(0, 0)

	tests := map[string]struct {
		frontend   *frontend
		serverName string
		wantAlert  bool
	}{
		"no server name":          {newTestFrontend(), "", true},
		"server name not allowed": {newTestFrontend(), "www.example.org", true},
		"connection limit":        {noRoom, "www.example.com", false},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			conn, err := net.Dial("tcp4", startTCP(t, test.frontend, false))
			if err != nil {
				t.Fatalf("dial: %v", err)
			}

			defer conn.Close()

			config := &tls.Config{ServerName: test.serverName, InsecureSkipVerify: true}
			err = tls.Client(conn, config).Handshake()

			gotAlert := err != nil && strings.Contains(err.Error(), "unrecognized name")
			if err == nil || gotAlert != test.wantAlert {
				t.Errorf("handshake error = %v, want an unrecognized name alert: %v", err, test.wantAlert)
			}
		})
	}
}
