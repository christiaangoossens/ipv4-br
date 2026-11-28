package proxy

import (
	"crypto/tls"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"time"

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

func TestPipeEndsAfterBackendCloses(t *testing.T) {
	halfCloseTimeout = 100 * time.Millisecond
	defer func() { halfCloseTimeout = 30 * time.Second }()

	client, clientPeer := tcpPair(t)
	backendConn, backendPeer := tcpPair(t)

	// The backend closes at once, and the client says nothing more.
	backendPeer.Close()

	done := make(chan struct{})

	go func() {
		pipe(client, backendConn)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("pipe still runs after the backend closed and the client stayed silent")
	}

	clientPeer.Close()
}

func TestSetUserTimeout(t *testing.T) {
	client, _ := tcpPair(t)

	if err := setUserTimeout(client); err != nil {
		t.Fatal(err)
	}

	socket, _ := client.SyscallConn()

	var (
		value int
		err   error
	)

	socket.Control(func(fd uintptr) {
		value, err = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpUserTimeout)
	})

	if err != nil || value != int(userTimeout.Milliseconds()) {
		t.Errorf("TCP_USER_TIMEOUT is %d, %v, want %d", value, err, userTimeout.Milliseconds())
	}
}

// tcpPair returns both ends of a loopback TCP connection, closed when the test ends.
func tcpPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()

	listener, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	defer listener.Close()

	dialed, err := net.DialTCP("tcp4", nil, listener.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	accepted, err := listener.AcceptTCP()
	if err != nil {
		t.Fatalf("accept: %v", err)
	}

	t.Cleanup(func() {
		dialed.Close()
		accepted.Close()
	})

	return dialed, accepted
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
		stats:     &stats{proxy: "test", protocol: "tcp"},
	}
}

func TestTCPRefusesClients(t *testing.T) {
	noRoom := newTestFrontend()
	noRoom.limits = newLimiter(0, 0)

	tests := map[string]struct {
		frontend   *frontend
		serverName string
		wantAlert  bool
		result     string
	}{
		"no server name":          {newTestFrontend(), "", true, "rejected"},
		"server name not allowed": {newTestFrontend(), "www.example.org", true, "rejected"},
		"connection limit":        {noRoom, "www.example.com", false, "refused"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if counted := test.frontend.stats.counters()[test.result].Load(); counted != 1 {
					t.Errorf("counted %d connections as %s, want 1", counted, test.result)
				}
			}()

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
