package siitdc

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// TestIntegration connects from an IPv4 client to the mapped IPv4 address of an IPv6 server, through the tun
// device siit0 of scripts/integration-test.sh. The server answers with the address it sees the client as.
func TestIntegration(t *testing.T) {
	if os.Getenv("IPV4BR_INTEGRATION") == "" {
		t.Skip("run scripts/integration-test.sh for this test")
	}

	listener, err := net.Listen("tcp6", "[2001:db8::1]:7007")
	if err != nil {
		t.Fatalf("server listen: %v", err)
	}

	defer listener.Close()

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			conn.Write([]byte(conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().String()))
			conn.Close()
		}
	}()

	cfg := &config.Config{SIIT: &config.SIIT{
		Tun:      "siit0",
		Prefix:   netip.MustParsePrefix("64:ff9b:1:6449:6:1000::/96"),
		Router:   netip.MustParseAddr("198.51.100.1"),
		Mappings: map[string]string{"198.51.100.10": "2001:db8::1"},
	}}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)

	go func() { stopped <- Run(ctx, cfg) }()

	defer func() {
		cancel()

		if err := <-stopped; err != nil {
			t.Errorf("Run: %v", err)
		}
	}()

	dialer := net.Dialer{LocalAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.1:0")), Timeout: time.Second}

	var conn net.Conn

	// Retry while the translator is still starting.
	for range 50 {
		if conn, err = dialer.Dial("tcp4", "198.51.100.10:7007"); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if err != nil {
		t.Fatalf("could not connect: %v", err)
	}

	defer conn.Close()

	answer, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}

	// The client 192.0.2.1 is c000:201 in hexadecimal.
	if want := "64:ff9b:1:6449:6:1000:c000:201"; string(answer) != want {
		t.Errorf("server saw %q, want %q", answer, want)
	}
}
