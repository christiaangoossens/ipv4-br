package proxy

import (
	"crypto/tls"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
)

// startProxy serves proxy on a loopback port and returns the address it listens on.
func startProxy(t *testing.T, proxy *tcpProxy) string {
	t.Helper()

	listener, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	t.Cleanup(func() { listener.Close() })

	go proxy.serve(listener)

	return listener.Addr().String()
}

// newTestProxy returns a proxy that only allows www.example.com and names below example.com.
func newTestProxy() *tcpProxy {
	return &tcpProxy{
		name: "test",
		dialer: &backend.Dialer{
			Source: netip.MustParsePrefix("64:ff9b:1:6449:6:2001::/96"),
			Policy: backend.NewPolicy([]netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}),
		},
		hostnames: []string{"*.example.com"},
		limits:    newLimiter(10, 10),
	}
}

func TestProxyRefusesClients(t *testing.T) {
	noRoom := newTestProxy()
	noRoom.limits = newLimiter(0, 0)

	tests := map[string]struct {
		proxy      *tcpProxy
		serverName string
		wantAlert  bool
	}{
		"no server name":          {newTestProxy(), "", true},
		"server name not allowed": {newTestProxy(), "www.example.org", true},
		"connection limit":        {noRoom, "www.example.com", false},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			conn, err := net.Dial("tcp4", startProxy(t, test.proxy))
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
