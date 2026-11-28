package proxy

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"

	"github.com/christiaangoossens/ipv4-br/internal/clienthello"
	"github.com/christiaangoossens/ipv4-br/internal/quic"
)

const (
	// maxDatagramSize is the largest datagram we pass on. Bigger ones are dropped, which QUIC's path MTU
	// discovery treats as lost. The limit also caps what a client can make us store.
	maxDatagramSize = 1500

	// maxConnectionIDsPerSession caps the connection IDs one backend can claim.
	maxConnectionIDsPerSession = 4

	// minDTLSHelloSize is the smallest datagram that can start a DTLS session: the record and handshake headers,
	// and the version and random of the ClientHello (RFC 6347 Section 4).
	minDTLSHelloSize = 13 + 12 + 2 + 32
)

// udpListener forwards QUIC and DTLS connections. Each connection is a session, found by the client's address and
// port. When a QUIC client's NAT moves it to another port, its session is found by the connection ID the backend
// chose.
type udpListener struct {
	*net.UDPConn
	frontend *frontend
	done     chan struct{}
	closing  sync.Once

	mutex         sync.Mutex
	sessions      map[netip.AddrPort]*udpSession
	connectionIDs map[string]*udpSession
}

// newUDPListener returns a listener that serves frontend on conn.
func newUDPListener(frontend *frontend, conn *net.UDPConn) *udpListener {
	return &udpListener{
		UDPConn:       conn,
		frontend:      frontend,
		done:          make(chan struct{}),
		sessions:      make(map[netip.AddrPort]*udpSession),
		connectionIDs: make(map[string]*udpSession),
	}
}

// serve reads datagrams until the listener is closed.
func (listener *udpListener) serve() {
	buffer := make([]byte, maxDatagramSize+1)

	for {
		n, client, err := listener.ReadFromUDPAddrPort(buffer)
		if errors.Is(err, net.ErrClosed) {
			return
		}

		if err != nil {
			slog.Warn("reading datagram", "proxy", listener.frontend.name, "error", err)

			continue
		}

		if n > maxDatagramSize {
			continue
		}

		client = netip.AddrPortFrom(client.Addr().Unmap(), client.Port())
		listener.dispatch(client, bytes.Clone(buffer[:n]))
	}
}

// Close stops the listener and every session on it.
func (listener *udpListener) Close() error {
	listener.closing.Do(func() { close(listener.done) })

	return listener.UDPConn.Close()
}

// dispatch hands a datagram to the session of its client. A datagram that could start a connection starts a new
// session: a QUIC Initial packet, or a DTLS handshake record.
func (listener *udpListener) dispatch(client netip.AddrPort, datagram []byte) {
	session := listener.find(client, datagram)

	quicInitial := len(datagram) >= quic.MinInitialSize && quic.IsLongHeader(datagram)
	dtlsHello := len(datagram) >= minDTLSHelloSize && clienthello.IsDTLSHandshake(datagram)

	if session == nil && (quicInitial || dtlsHello) {
		session = listener.start(client)
	}

	if session == nil {
		return
	}

	select {
	case session.incoming <- datagram:
	default:
		// The session can't keep up, so drop the datagram, as a busy network would.
		listener.frontend.stats.droppedDatagrams.Add(1)
	}
}

// start starts a session for client, unless the limits are reached.
func (listener *udpListener) start(client netip.AddrPort) *udpSession {
	if !listener.frontend.limits.acquire(client.Addr()) {
		// Debug: one spoofed datagram would otherwise make a log line.
		slog.Debug("connection limit reached", "proxy", listener.frontend.name, "client", client)
		listener.frontend.stats.refused.Add(1)

		return nil
	}

	session := newUDPSession(listener, client)

	listener.mutex.Lock()
	listener.sessions[client] = session
	listener.mutex.Unlock()

	go session.run()

	return session
}

// find returns the session of client. A client that its NAT moved to another port is found by the connection
// ID in its short header packets, but only from the same address, because the backend keeps seeing the address
// the session started with.
func (listener *udpListener) find(client netip.AddrPort, datagram []byte) *udpSession {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()

	if session, ok := listener.sessions[client]; ok {
		return session
	}

	session := listener.byConnectionID(datagram)
	if session == nil || session.client().Addr() != client.Addr() {
		return nil
	}

	slog.Debug("client moved to another port", "proxy", listener.frontend.name, "client", session.client(), "port", client.Port())

	delete(listener.sessions, session.client())
	listener.sessions[client] = session
	session.setClient(client)

	return session
}

// byConnectionID returns the session whose backend chose the connection ID a short header packet is sent to.
// The packet doesn't say how long the connection ID is, so it tries every length.
func (listener *udpListener) byConnectionID(datagram []byte) *udpSession {
	if len(datagram) == 0 || quic.IsLongHeader(datagram) {
		return nil
	}

	for length := 1; length <= quic.MaxConnectionIDLength && length < len(datagram); length++ {
		if session, ok := listener.connectionIDs[string(datagram[1:1+length])]; ok {
			return session
		}
	}

	return nil
}

// addConnectionID lets session be found by id. A connection ID that another session has stays with it.
func (listener *udpListener) addConnectionID(session *udpSession, id []byte) {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()

	if _, taken := listener.connectionIDs[string(id)]; taken || len(session.connectionIDs) >= maxConnectionIDsPerSession {
		return
	}

	listener.connectionIDs[string(id)] = session
	session.connectionIDs = append(session.connectionIDs, string(id))
}

// sentToBackendID reports whether datagram is sent to a connection ID that session's backend chose. Only a
// client that got the backend's answers can do that, so it proves the client's address is real.
func (listener *udpListener) sentToBackendID(session *udpSession, datagram []byte) bool {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()

	for _, id := range session.connectionIDs {
		if quic.HasDestinationID(datagram, []byte(id)) {
			return true
		}
	}

	return false
}

// remove forgets session.
func (listener *udpListener) remove(session *udpSession) {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()

	if listener.sessions[session.client()] == session {
		delete(listener.sessions, session.client())
	}

	for _, id := range session.connectionIDs {
		delete(listener.connectionIDs, id)
	}
}
