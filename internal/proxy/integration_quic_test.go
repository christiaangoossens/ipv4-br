package proxy

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/quic/quictest"
)

// TestIntegrationQUIC sends a ClientHello over two Initial packets through the proxy to a backend, then moves
// the client to a new port, as a NAT does, and checks that the proxy follows it by the backend's connection ID.
// It needs the namespaces of scripts/integration-test.sh.
func TestIntegrationQUIC(t *testing.T) {
	if os.Getenv("IPV4BR_INTEGRATION") == "" {
		t.Skip("run scripts/integration-test.sh for this test")
	}

	startQUICBackend(t, "[2001:db8::1]:8443")
	startRun(t, integrationConfig)

	proxyAddress := netip.MustParseAddrPort("192.0.2.100:8443")
	initials := quictest.Initials(quictest.Version1, []byte("clientid"), quictest.ClientHello("www.example.com"), 100)

	// The client connects from 192.0.2.1, which is c000:201 in hexadecimal.
	client := bindUDP(t, "192.0.2.1:0")
	answer := exchange(t, client, proxyAddress, initials...)

	if want := "64:ff9b:1:6449:6:2001:c000:201 1200"; answer != want {
		t.Errorf("backend answered %q, want %q", answer, want)
	}

	rebound := bindUDP(t, "192.0.2.1:0")
	answer = exchange(t, rebound, proxyAddress, shortHeader(serverID))

	// Same session, so the backend still sees the source of the first port.
	if want := fmt.Sprintf("64:ff9b:1:6449:6:2001:c000:201 %d", len(shortHeader(serverID))); answer != want {
		t.Errorf("after moving to a new port, backend answered %q, want %q", answer, want)
	}
}

// startQUICBackend answers every datagram on address like a QUIC server, with a long header that announces
// serverID. The text after it is the source address it saw and the size of the datagram.
func startQUICBackend(t *testing.T, address string) {
	t.Helper()

	conn := bindUDP(t, address)
	header := slices.Concat([]byte{0xc0, 0, 0, 0, 1, 0, byte(len(serverID))}, serverID)

	go func() {
		buffer := make([]byte, 65535)

		for {
			n, source, err := conn.ReadFromUDPAddrPort(buffer)
			if err != nil {
				return
			}

			answer := fmt.Sprintf("%v %d", source.Addr(), n)
			conn.WriteToUDPAddrPort(slices.Concat(header, []byte(answer)), source)
		}
	}()
}

// exchange sends datagrams from conn to address and returns the text of the first answer, after its long
// header. It sends again while the proxy is still starting.
func exchange(t *testing.T, conn *net.UDPConn, address netip.AddrPort, datagrams ...[]byte) string {
	t.Helper()

	buffer := make([]byte, 65535)

	for range 50 {
		for _, datagram := range datagrams {
			conn.WriteToUDPAddrPort(datagram, address)
		}

		conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))

		n, err := conn.Read(buffer)
		if err == nil {
			_, text, _ := strings.Cut(string(buffer[:n]), string(serverID))

			return text
		}
	}

	t.Fatalf("no answer through %v", address)

	return ""
}

// bindUDP opens a UDP socket on address until the test ends.
func bindUDP(t *testing.T, address string) *net.UDPConn {
	t.Helper()

	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort(address)))
	if err != nil {
		t.Fatalf("listen on %s: %v", address, err)
	}

	t.Cleanup(func() { conn.Close() })

	return conn
}
