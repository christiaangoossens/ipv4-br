package proxy

import (
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/quic/quictest"
)

var (
	testClient = netip.MustParseAddrPort("192.0.2.1:50000")

	// serverID is the connection ID the test backends choose.
	serverID = []byte("serverid")
)

// newTestUDPListener returns a listener for frontend on a loopback UDP port. It doesn't serve: the tests hand it
// datagrams themselves.
func newTestUDPListener(t *testing.T, frontend *frontend) *udpListener {
	t.Helper()

	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	listener := newUDPListener(frontend, conn)
	t.Cleanup(func() { listener.Close() })

	return listener
}

// sessionCount returns how many sessions listener has.
func sessionCount(listener *udpListener) int {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()

	return len(listener.sessions)
}

// waitForSessions waits until listener has want sessions.
func waitForSessions(t *testing.T, listener *udpListener, want int) {
	t.Helper()

	for range 100 {
		if sessionCount(listener) == want {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("got %d sessions, want %d", sessionCount(listener), want)
}

// clientInitials returns the Initial packets of a client asking for serverName.
func clientInitials(serverName string) [][]byte {
	return quictest.Initials(quictest.Version1, []byte("clientid"), quictest.ClientHello(serverName), 100)
}

// shortHeader returns a 1-RTT packet to the connection ID id.
func shortHeader(id []byte) []byte {
	return slices.Concat([]byte{0x40}, id, []byte("ping"))
}

func TestUDPStartsSessionsOnlyForInitials(t *testing.T) {
	listener := newTestUDPListener(t, newTestFrontend())

	for name, datagram := range map[string][]byte{
		"empty":              {},
		"short header":       shortHeader(serverID),
		"Initial under 1200": clientInitials("www.example.com")[0][:1000],
	} {
		listener.dispatch(testClient, datagram)

		if sessionCount(listener) != 0 {
			t.Errorf("%s: started a session", name)
		}
	}

	// A long header of the right size starts a session, which ends when it turns out not to be an Initial.
	listener.dispatch(testClient, slices.Concat([]byte{0xc0}, make([]byte, 1300)))

	if sessionCount(listener) != 1 {
		t.Fatal("a long header of 1300 bytes did not start a session")
	}

	waitForSessions(t, listener, 0)
}

func TestUDPEndsSessionsWithoutUsableName(t *testing.T) {
	listener := newTestUDPListener(t, newTestFrontend())

	for _, initial := range clientInitials("www.example.org") {
		listener.dispatch(testClient, initial)
	}

	if sessionCount(listener) != 1 {
		t.Fatal("the Initials did not start a session")
	}

	waitForSessions(t, listener, 0)

	limits := listener.frontend.limits
	limits.mutex.Lock()
	defer limits.mutex.Unlock()

	if limits.total != 0 {
		t.Errorf("the session still holds %d connections of the limit", limits.total)
	}
}

func TestUDPConnectionLimit(t *testing.T) {
	frontend := newTestFrontend()
	frontend.limits = newLimiter(0, 0)
	listener := newTestUDPListener(t, frontend)

	listener.dispatch(testClient, clientInitials("www.example.com")[0])

	if sessionCount(listener) != 0 {
		t.Error("started a session without room in the limits")
	}
}

func TestUDPFindsSessionByConnectionID(t *testing.T) {
	listener := newTestUDPListener(t, newTestFrontend())

	session := newUDPSession(listener, testClient)
	listener.sessions[testClient] = session
	listener.addConnectionID(session, serverID)

	rebound := netip.MustParseAddrPort("192.0.2.1:60000")
	otherClient := netip.MustParseAddrPort("192.0.2.2:50000")

	if listener.find(otherClient, shortHeader(serverID)) != nil {
		t.Error("another client address took over the session")
	}

	if listener.find(rebound, shortHeader([]byte("unknown!"))) != nil {
		t.Error("found a session for an unknown connection ID")
	}

	if listener.find(rebound, shortHeader(serverID)) != session {
		t.Fatal("did not follow the client to its new port")
	}

	if session.client() != rebound || listener.sessions[rebound] != session || listener.sessions[testClient] != nil {
		t.Errorf("the session did not move to the new port: client %v, sessions %v", session.client(), listener.sessions)
	}
}

func TestUDPSentToBackendID(t *testing.T) {
	listener := newTestUDPListener(t, newTestFrontend())

	session := newUDPSession(listener, testClient)
	listener.addConnectionID(session, serverID)

	// A spoofer doesn't see the backend's answers, so it can only send to the ID it chose itself.
	if listener.sentToBackendID(session, clientInitials("www.example.com")[0]) {
		t.Error("an Initial to the client's own connection ID established the session")
	}

	if !listener.sentToBackendID(session, shortHeader(serverID)) {
		t.Error("a packet to the backend's connection ID did not establish the session")
	}
}
