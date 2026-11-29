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

	go answerWithPeer(listener)

	runTranslator(t, map[string]string{"198.51.100.10": "2001:db8::1"})

	answer := dialAndRead(t, "192.0.2.1", "198.51.100.10:7007")

	// The client 192.0.2.1 is c000:201 in hexadecimal.
	if want := "64:ff9b:1:6449:6:1000:c000:201"; answer != want {
		t.Errorf("server saw %q, want %q", answer, want)
	}
}

// answerWithPeer answers every connection on listener with the client's address, until the listener closes.
func answerWithPeer(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}

		conn.Write([]byte(conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().String()))
		conn.Close()
	}
}

// runTranslator runs the translator on siit0 with these mappings, until the test ends.
func runTranslator(t *testing.T, mappings map[string]string) {
	t.Helper()

	cfg := &config.Config{SIIT: &config.SIIT{
		Tun:      "siit0",
		Prefix:   netip.MustParsePrefix("64:ff9b:1:6449:6:1000::/96"),
		Router:   netip.MustParseAddr("198.51.100.1"),
		Mappings: mappings,
	}}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)

	go func() { stopped <- Run(ctx, cfg) }()

	t.Cleanup(func() {
		cancel()

		if err := <-stopped; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
}

// dialAndRead connects from source to address over TCP, and returns everything the server sends. It retries while
// the translator is still starting.
func dialAndRead(t *testing.T, source, address string) string {
	t.Helper()

	dialer := net.Dialer{
		LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(source), 0)),
		Timeout:   time.Second,
	}

	var (
		conn net.Conn
		err  error
	)

	for range 50 {
		if conn, err = dialer.Dial("tcp", address); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if err != nil {
		t.Fatalf("could not connect from %s: %v", source, err)
	}

	defer conn.Close()

	conn.SetDeadline(time.Now().Add(5 * time.Second))

	answer, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}

	return string(answer)
}
