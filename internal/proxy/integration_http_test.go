package proxy

import (
	"bufio"
	"net"
	"net/http"
	"net/netip"
	"os"
	"testing"
	"time"
)

// TestIntegrationHTTP sends an HTTP request through the proxy to a backend, which answers with the source
// address it saw. It needs the namespaces of scripts/integration-test.sh.
func TestIntegrationHTTP(t *testing.T) {
	if os.Getenv("IPV4BR_INTEGRATION") == "" {
		t.Skip("run scripts/integration-test.sh for this test")
	}

	startHTTPBackend(t, "[2001:db8::1]:8080")
	startRun(t, integrationConfig)

	dialer := net.Dialer{LocalAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.1:0"))}

	var (
		conn net.Conn
		err  error
	)

	// Retry while the proxy is still starting.
	for range 50 {
		if conn, err = dialer.Dial("tcp4", "192.0.2.100:8080"); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if err != nil {
		t.Fatalf("could not connect: %v", err)
	}

	defer conn.Close()

	conn.Write([]byte("GET / HTTP/1.1\r\nHost: www.example.com:8080\r\n\r\n"))

	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}

	// The client connects from 192.0.2.1, which is c000:201 in hexadecimal.
	if want := "64:ff9b:1:6449:6:2001:c000:201"; response.Header.Get("Source") != want {
		t.Errorf("backend saw %q, want %q", response.Header.Get("Source"), want)
	}
}

// startHTTPBackend serves HTTP on address, and answers with the source address it saw in a Source header.
func startHTTPBackend(t *testing.T, address string) {
	t.Helper()

	listener, err := net.Listen("tcp6", address)
	if err != nil {
		t.Fatalf("backend listen: %v", err)
	}

	t.Cleanup(func() { listener.Close() })

	go http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		source, _ := netip.ParseAddrPort(r.RemoteAddr)
		w.Header().Set("Source", source.Addr().String())
	}))
}
