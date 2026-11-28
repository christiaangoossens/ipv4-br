package proxy

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/clienthello"
	"github.com/christiaangoossens/ipv4-br/internal/quic"
)

const (
	// sessionQueueLength is how many datagrams from a client may wait for its session.
	sessionQueueLength = 16

	// maxHelloDatagrams is how many datagrams a client may send before its ClientHello is complete.
	maxHelloDatagrams = 16

	// handshakeTimeout ends a session whose client doesn't answer the backend, such as one started with a
	// spoofed source address.
	handshakeTimeout = 10 * time.Second

	// idleTimeout ends a session whose client sent nothing for this long.
	idleTimeout = 3 * time.Minute
)

// udpSession relays the datagrams of one client to its backend and back.
type udpSession struct {
	listener *udpListener
	incoming chan []byte
	address  atomic.Pointer[netip.AddrPort]

	// connectionIDs are the IDs the backend chose. Only the listener uses them, under its mutex.
	connectionIDs []string
}

// newUDPSession returns a session for client on listener.
func newUDPSession(listener *udpListener, client netip.AddrPort) *udpSession {
	session := &udpSession{
		listener: listener,
		incoming: make(chan []byte, sessionQueueLength),
	}

	session.setClient(client)

	return session
}

// client returns the client's current address and port.
func (session *udpSession) client() netip.AddrPort {
	return *session.address.Load()
}

// setClient moves the session to the client's new address and port.
func (session *udpSession) setClient(client netip.AddrPort) {
	session.address.Store(&client)
}

// run reads the ClientHello, connects to the backend and relays datagrams until the session is idle.
func (session *udpSession) run() {
	frontend := session.listener.frontend
	client := session.client()

	defer session.listener.remove(session)
	defer frontend.limits.release(client.Addr())
	defer recoverPanic(frontend.name)

	log := slog.With("proxy", frontend.name, "client", client)

	serverName, datagrams, dtls, err := session.readHello()
	if err != nil {
		log.Debug("reading ClientHello", "error", err)
		frontend.stats.rejected.Add(1)

		return
	}

	name, ok := frontend.backendHostname(serverName)
	if !ok {
		log.Debug("no usable server name", "server_name", serverName)
		frontend.stats.rejected.Add(1)

		return
	}

	port := session.listener.LocalAddr().(*net.UDPAddr).AddrPort().Port()

	start := time.Now()
	backendConn, err := frontend.dialer.DialUDP(context.Background(), name, client, port)
	frontend.finishDial(log, name, start, err)

	if err != nil {
		return
	}

	defer backendConn.Close()

	log = log.With("hostname", name, "backend", backendConn.RemoteAddr())

	for _, datagram := range datagrams {
		backendConn.Write(datagram)
		frontend.stats.bytesFromClient.Add(int64(len(datagram)))
	}

	copied := make(chan struct{})

	go func() {
		defer close(copied)
		session.copyToClient(backendConn, datagrams[0])
	}()

	// The proxy doesn't check DTLS cookies, so a DTLS session doesn't wait for proof of the client's address.
	session.copyToBackend(backendConn, dtls, log)

	// Stop copyToClient before the session is removed, so it can't add connection IDs after that.
	backendConn.Close()
	<-copied
}

// readHello reads the client's datagrams until they hold its whole ClientHello, and returns them all for the
// backend. The first datagram says whether it is QUIC or DTLS, which readHello also returns. Only that one must
// hold a part of the ClientHello: later QUIC datagrams can also be 0-RTT, for example.
func (session *udpSession) readHello() (string, [][]byte, bool, error) {
	var (
		hello interface {
			Add(datagram []byte) (string, bool, error)
		}
		datagrams [][]byte
		dtls      bool
	)

	timeout := time.NewTimer(helloTimeout)
	defer timeout.Stop()

	for len(datagrams) < maxHelloDatagrams {
		select {
		case datagram := <-session.incoming:
			datagrams = append(datagrams, datagram)

			if hello == nil {
				dtls = !quic.IsLongHeader(datagram)
				hello = &quic.Hello{}

				if dtls {
					hello = &clienthello.DTLSHello{}
				}
			}

			serverName, done, err := hello.Add(datagram)
			if err != nil && len(datagrams) == 1 {
				return "", nil, false, err
			}

			if done {
				return serverName, datagrams, dtls, nil
			}

		case <-timeout.C:
			return "", nil, false, errors.New("no whole ClientHello in time")

		case <-session.listener.done:
			return "", nil, false, net.ErrClosed
		}
	}

	return "", nil, false, errors.New("too many datagrams without a whole ClientHello")
}

// copyToBackend sends the client's datagrams to the backend until the client is idle or the listener closes.
// Until the client proves its address is real, it only gets the short handshakeTimeout, and isn't logged yet: a
// faked address could otherwise flood the logs. A datagram that is too big for the path to the backend is dropped.
func (session *udpSession) copyToBackend(backendConn *net.UDPConn, established bool, log *slog.Logger) {
	stats := session.listener.frontend.stats

	timeout := handshakeTimeout
	if established {
		timeout = idleTimeout
		log.Info("proxying")
		stats.proxied.Add(1)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case datagram := <-session.incoming:
			backendConn.Write(datagram)
			stats.bytesFromClient.Add(int64(len(datagram)))

			if !established && session.listener.sentToBackendID(session, datagram) {
				established = true
				log.Info("proxying")
				stats.proxied.Add(1)
			}

			if established {
				timer.Reset(idleTimeout)
			}

		case <-timer.C:
			if !established {
				stats.unproven.Add(1)
			}

			return

		case <-session.listener.done:
			return
		}
	}
}

// copyToClient sends the backend's datagrams to the client, wherever it is now, until the backend socket is
// closed. It remembers the connection IDs the backend chooses, to recognize the client by them. The ID the client
// chose in its first datagram doesn't count, even when the backend reuses it: a faked client knows that one.
func (session *udpSession) copyToClient(backendConn *net.UDPConn, first []byte) {
	buffer := make([]byte, maxDatagramSize+1)

	for {
		n, err := backendConn.Read(buffer)
		if errors.Is(err, net.ErrClosed) {
			return
		}

		if err != nil || n > maxDatagramSize {
			// For example an ICMP error from the backend: the next datagram may still arrive.
			continue
		}

		if id := quic.SourceConnectionID(buffer[:n]); id != nil && !quic.HasDestinationID(first, id) {
			session.listener.addConnectionID(session, id)
		}

		session.listener.WriteToUDPAddrPort(buffer[:n], session.client())
		session.listener.frontend.stats.bytesToClient.Add(int64(n))
	}
}
