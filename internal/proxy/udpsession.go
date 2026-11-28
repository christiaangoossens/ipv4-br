package proxy

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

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

	serverName, datagrams, err := session.readHello()
	if err != nil {
		log.Debug("reading QUIC ClientHello", "error", err)

		return
	}

	name, ok := frontend.backendHostname(serverName)
	if !ok {
		log.Debug("no usable server name", "server_name", serverName)

		return
	}

	port := session.listener.LocalAddr().(*net.UDPAddr).AddrPort().Port()

	backendConn, err := frontend.dialer.DialUDP(context.Background(), name, client, port)
	if err != nil {
		logDialError(log, name, err)

		return
	}

	defer backendConn.Close()

	log.Info("proxying", "hostname", name, "backend", backendConn.RemoteAddr())

	for _, datagram := range datagrams {
		backendConn.Write(datagram)
	}

	copied := make(chan struct{})

	go func() {
		defer close(copied)
		session.copyToClient(backendConn)
	}()

	session.copyToBackend(backendConn)

	// Stop copyToClient before the session is removed, so it can't add connection IDs after that.
	backendConn.Close()
	<-copied
}

// readHello reads the client's datagrams until they hold its whole ClientHello, and returns them all for the
// backend. Only the first datagram must be an Initial: later ones can also be 0-RTT, for example.
func (session *udpSession) readHello() (string, [][]byte, error) {
	var (
		hello     quic.Hello
		datagrams [][]byte
	)

	timeout := time.NewTimer(helloTimeout)
	defer timeout.Stop()

	for len(datagrams) < maxHelloDatagrams {
		select {
		case datagram := <-session.incoming:
			datagrams = append(datagrams, datagram)

			serverName, done, err := hello.Add(datagram)
			if err != nil && len(datagrams) == 1 {
				return "", nil, err
			}

			if done {
				return serverName, datagrams, nil
			}

		case <-timeout.C:
			return "", nil, errors.New("no whole ClientHello in time")

		case <-session.listener.done:
			return "", nil, net.ErrClosed
		}
	}

	return "", nil, errors.New("too many datagrams without a whole ClientHello")
}

// copyToBackend sends the client's datagrams to the backend until the client is idle or the listener closes.
// Until the client proves its address is real, it only gets the short handshakeTimeout. A datagram that is too
// big for the path to the backend is dropped.
func (session *udpSession) copyToBackend(backendConn *net.UDPConn) {
	established := false

	timer := time.NewTimer(handshakeTimeout)
	defer timer.Stop()

	for {
		select {
		case datagram := <-session.incoming:
			backendConn.Write(datagram)

			if !established && session.listener.sentToBackendID(session, datagram) {
				established = true
			}

			if established {
				timer.Reset(idleTimeout)
			}

		case <-timer.C:
			return

		case <-session.listener.done:
			return
		}
	}
}

// copyToClient sends the backend's datagrams to the client, wherever it is now, until the backend socket is
// closed. It remembers the connection IDs the backend chooses, to recognize the client by them.
func (session *udpSession) copyToClient(backendConn *net.UDPConn) {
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

		if id := quic.SourceConnectionID(buffer[:n]); id != nil {
			session.listener.addConnectionID(session, id)
		}

		session.listener.WriteToUDPAddrPort(buffer[:n], session.client())
	}
}
