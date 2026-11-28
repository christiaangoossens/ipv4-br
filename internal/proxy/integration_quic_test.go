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

	// The proxy sends answers to the client's newest port, so late answers to the Initials would reach the new one.
	drain(client)

	rebound := bindUDP(t, "192.0.2.1:0")
	answer = exchange(t, rebound, proxyAddress, shortHeader(serverID))

	// Same session, so the backend still sees the source of the first port.
	if want := fmt.Sprintf("64:ff9b:1:6449:6:2001:c000:201 %d", len(shortHeader(serverID))); answer != want {
		t.Errorf("after moving to a new port, backend answered %q, want %q", answer, want)
	}
}

// TestIntegrationQUICTimeouts checks that a QUIC client that never sends to the backend's connection ID, such as
// one with a spoofed address, loses its session after the handshake timeout and its place in the limits, while a
// client that does keeps its session. DTLS has no such proof, so a DTLS client keeps its session too. It waits out
// the real timeout.
func TestIntegrationQUICTimeouts(t *testing.T) {
	if os.Getenv("IPV4BR_INTEGRATION") == "" {
		t.Skip("run scripts/integration-test.sh for this test")
	}

	startQUICBackend(t, "[2001:db8::1]:8443")
	startRun(t, integrationConfig+"limits:\n  max_per_client: 3\n")

	proxyAddress := netip.MustParseAddrPort("192.0.2.100:8443")
	initials := quictest.Initials(quictest.Version1, []byte("clientid"), quictest.ClientHello("www.example.com"), 100)

	established := bindUDP(t, "192.0.2.1:0")
	exchange(t, established, proxyAddress, initials...)
	exchange(t, established, proxyAddress, shortHeader(serverID))

	unproven := bindUDP(t, "192.0.2.1:0")
	exchange(t, unproven, proxyAddress, initials...)

	dtls := bindUDP(t, "192.0.2.1:0")
	exchange(t, dtls, proxyAddress, dtlsHello(t))

	time.Sleep(handshakeTimeout + time.Second)

	exchange(t, established, proxyAddress, shortHeader(serverID))

	if !answered(dtls, proxyAddress, []byte("ping")) {
		t.Error("the DTLS session ended after the handshake timeout")
	}

	// A short header never starts a session, so only a living session gets an answer.
	if answered(unproven, proxyAddress, shortHeader([]byte("clientid"))) {
		t.Error("the unproven session outlived the handshake timeout")
	}

	// The ended session made room again in the limit of 3 per client.
	exchange(t, bindUDP(t, "192.0.2.1:0"), proxyAddress, initials...)
}

// answered reports whether address answers datagram from conn. It first drops the answers still waiting on conn.
func answered(conn *net.UDPConn, address netip.AddrPort, datagram []byte) bool {
	buffer := make([]byte, 65535)

	drain(conn)

	conn.WriteToUDPAddrPort(datagram, address)
	conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))

	_, err := conn.Read(buffer)

	return err == nil
}

// drain drops the answers still on their way to conn, until none arrives for 100 ms.
func drain(conn *net.UDPConn) {
	buffer := make([]byte, 65535)

	for {
		conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))

		if _, err := conn.Read(buffer); err != nil {
			return
		}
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

	var err error

	for range 50 {
		for _, datagram := range datagrams {
			conn.WriteToUDPAddrPort(datagram, address)
		}

		conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))

		var n int
		if n, err = conn.Read(buffer); err == nil {
			_, text, _ := strings.Cut(string(buffer[:n]), string(serverID))

			return text
		}
	}

	t.Fatalf("no answer through %v: %v", address, err)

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
