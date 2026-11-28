// Package proxy forwards IPv4 clients to the IPv6 backend they ask for by name.
package proxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/clienthello"
)

const (
	// helloTimeout is how long a client gets to send its whole ClientHello, or HTTP request head.
	helloTimeout = 5 * time.Second

	// helloReadLimit caps what a client may send before its ClientHello is complete. A 16 KiB hello in
	// normal records takes a little more than 16 KiB; this leaves room, but not for thousands of tiny records.
	helloReadLimit = 32 << 10
)

// halfCloseTimeout is how long a client may keep sending after the backend has closed its side. A variable, so
// tests can shorten it.
var halfCloseTimeout = 30 * time.Second

const (
	// userTimeout ends a connection whose client hasn't acknowledged our data for this long, also when it keeps
	// its receive window at zero to hold the connection open.
	userTimeout = 60 * time.Second

	// tcpUserTimeout is TCP_USER_TIMEOUT from linux/tcp.h, which the syscall package lacks.
	tcpUserTimeout = 18
)

// alertUnrecognizedName is a fatal unrecognized_name TLS alert (RFC 8446 Section 6), for clients without a
// usable server name.
var alertUnrecognizedName = []byte{21, 3, 1, 0, 2, 2, 112}

// tcpListener forwards TLS connections to the backend that their server name resolves to, or HTTP connections
// by the host of their first request.
type tcpListener struct {
	*net.TCPListener
	frontend *frontend
	http     bool
}

// serve accepts connections until the listener is closed.
func (listener *tcpListener) serve() {
	for {
		client, err := listener.AcceptTCP()
		if errors.Is(err, net.ErrClosed) {
			return
		}

		if err != nil {
			// For example out of file descriptors: wait a moment instead of spinning.
			slog.Warn("accepting connection", "proxy", listener.frontend.name, "error", err)
			time.Sleep(100 * time.Millisecond)

			continue
		}

		go listener.handle(client)
	}
}

// handle proxies one client connection, and closes it when done.
func (listener *tcpListener) handle(client *net.TCPConn) {
	defer client.Close()

	frontend := listener.frontend
	defer recoverPanic(frontend.name)

	clientAddr := client.RemoteAddr().(*net.TCPAddr).AddrPort()
	log := slog.With("proxy", frontend.name, "client", clientAddr)

	if !frontend.limits.acquire(clientAddr.Addr()) {
		// Debug, because a flood would otherwise also flood the logs.
		log.Debug("connection limit reached")
		frontend.stats.refused.Add(1)

		return
	}

	defer frontend.limits.release(clientAddr.Addr())

	if err := setUserTimeout(client); err != nil {
		log.Warn("setting the TCP user timeout", "error", err)

		return
	}

	read, refusal := clienthello.ReadServerName, alertUnrecognizedName
	if listener.http {
		read, refusal = readHost, responseMisdirected
	}

	serverName, peeked, err := peekName(client, read)
	if err != nil {
		log.Debug("reading server name", "error", err)
		frontend.stats.rejected.Add(1)

		return
	}

	name, ok := frontend.backendHostname(serverName)
	if !ok {
		log.Debug("no usable server name", "server_name", serverName)
		frontend.stats.rejected.Add(1)
		client.Write(refusal)

		return
	}

	port := client.LocalAddr().(*net.TCPAddr).AddrPort().Port()

	start := time.Now()
	backendConn, err := frontend.dialer.DialTCP(context.Background(), name, clientAddr, port)
	frontend.finishDial(log, name, start, err)

	if err != nil {
		return
	}

	defer backendConn.Close()

	log.Info("proxying", "hostname", name, "backend", backendConn.RemoteAddr())
	frontend.stats.proxied.Add(1)

	if _, err := backendConn.Write(peeked); err != nil {
		return
	}

	fromClient, toClient := pipe(client, backendConn)
	frontend.stats.bytesFromClient.Add(int64(len(peeked)) + fromClient)
	frontend.stats.bytesToClient.Add(toClient)
}

// peekName reads the server name with read within helloTimeout. It also returns the bytes it read, because the
// backend needs them too.
func peekName(client *net.TCPConn, read func(io.Reader) (string, error)) (string, []byte, error) {
	var peeked bytes.Buffer

	if err := client.SetReadDeadline(time.Now().Add(helloTimeout)); err != nil {
		return "", nil, err
	}

	serverName, err := read(io.TeeReader(io.LimitReader(client, helloReadLimit), &peeked))
	if err != nil {
		return "", nil, err
	}

	if err := client.SetReadDeadline(time.Time{}); err != nil {
		return "", nil, err
	}

	return serverName, peeked.Bytes(), nil
}

// setUserTimeout sets userTimeout on conn.
func setUserTimeout(conn *net.TCPConn) error {
	socket, err := conn.SyscallConn()
	if err != nil {
		return err
	}

	var optionErr error

	err = socket.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpUserTimeout, int(userTimeout.Milliseconds()))
	})
	if err != nil {
		return err
	}

	return optionErr
}

// pipe copies both directions until both are done, and returns the bytes copied from and to the client. Between
// two *net.TCPConn, io.Copy uses splice(2), so the data never leaves the kernel.
func pipe(client, backendConn *net.TCPConn) (fromClient, toClient int64) {
	done := make(chan struct{})

	go func() {
		fromClient, _ = io.Copy(backendConn, client)
		backendConn.CloseWrite()
		close(done)
	}()

	toClient, _ = io.Copy(client, backendConn)
	client.CloseWrite()

	// The backend is done. A client that then stays silent would keep its place in the limits forever.
	client.SetReadDeadline(time.Now().Add(halfCloseTimeout))

	<-done

	return fromClient, toClient
}
