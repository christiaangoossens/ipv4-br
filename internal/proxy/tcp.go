// Package proxy forwards IPv4 client connections to the IPv6 backend named in their ClientHello.
package proxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/backend"
	"github.com/christiaangoossens/ipv4-br/internal/clienthello"
)

const (
	// helloTimeout is how long a client gets to send its whole ClientHello.
	helloTimeout = 5 * time.Second

	// helloReadLimit caps what a client may send before its ClientHello is complete. A 16 KiB hello in
	// normal records takes a little more than 16 KiB; this leaves room, but not for thousands of tiny records.
	helloReadLimit = 32 << 10
)

// alertUnrecognizedName is a fatal unrecognized_name TLS alert (RFC 8446 Section 6), for clients without a
// usable server name.
var alertUnrecognizedName = []byte{21, 3, 1, 0, 2, 2, 112}

// tcpProxy forwards TLS connections to the backend that their server name resolves to. The hostnames and
// defaultHostname settings are those of config.Proxy.
type tcpProxy struct {
	name            string
	dialer          *backend.Dialer
	hostnames       []string
	defaultHostname string
	limits          *limiter
}

// serve accepts connections on listener until the listener is closed.
func (proxy *tcpProxy) serve(listener *net.TCPListener) {
	for {
		client, err := listener.AcceptTCP()
		if errors.Is(err, net.ErrClosed) {
			return
		}

		if err != nil {
			// For example out of file descriptors: wait a moment instead of spinning.
			slog.Warn("accepting connection", "proxy", proxy.name, "error", err)
			time.Sleep(100 * time.Millisecond)

			continue
		}

		go proxy.handle(client)
	}
}

// handle proxies one client connection, and closes it when done.
func (proxy *tcpProxy) handle(client *net.TCPConn) {
	defer client.Close()
	defer recoverPanic(proxy.name)

	clientAddr := client.RemoteAddr().(*net.TCPAddr).AddrPort()
	log := slog.With("proxy", proxy.name, "client", clientAddr)

	if !proxy.limits.acquire(clientAddr.Addr()) {
		log.Info("connection limit reached")

		return
	}

	defer proxy.limits.release(clientAddr.Addr())

	serverName, peeked, err := readHello(client)
	if err != nil {
		log.Debug("reading ClientHello", "error", err)

		return
	}

	name, ok := proxy.backendHostname(serverName)
	if !ok {
		log.Debug("no usable server name", "server_name", serverName)
		client.Write(alertUnrecognizedName)

		return
	}

	port := client.LocalAddr().(*net.TCPAddr).AddrPort().Port()

	backendConn, err := proxy.dialer.DialTCP(context.Background(), name, clientAddr, port)
	if errors.Is(err, backend.ErrDenied) || errors.Is(err, backend.ErrNotAllowed) {
		log.Debug("backend not allowed", "hostname", name, "error", err)

		return
	}

	if err != nil {
		log.Info("connecting to backend", "hostname", name, "error", err)

		return
	}

	defer backendConn.Close()

	log.Info("proxying", "hostname", name, "backend", backendConn.RemoteAddr())

	if _, err := backendConn.Write(peeked); err != nil {
		return
	}

	pipe(client, backendConn)
}

// readHello reads the ClientHello within helloTimeout and returns its server name. It also returns the bytes
// it read, because the backend needs them too.
func readHello(client *net.TCPConn) (string, []byte, error) {
	var peeked bytes.Buffer

	if err := client.SetReadDeadline(time.Now().Add(helloTimeout)); err != nil {
		return "", nil, err
	}

	serverName, err := clienthello.ReadServerName(io.TeeReader(io.LimitReader(client, helloReadLimit), &peeked))
	if err != nil {
		return "", nil, err
	}

	if err := client.SetReadDeadline(time.Time{}); err != nil {
		return "", nil, err
	}

	return serverName, peeked.Bytes(), nil
}

// pipe copies both directions until both are done. Between two *net.TCPConn, io.Copy uses splice(2), so the
// data never leaves the kernel.
func pipe(client, backendConn *net.TCPConn) {
	done := make(chan struct{})

	go func() {
		io.Copy(backendConn, client)
		backendConn.CloseWrite()
		close(done)
	}()

	io.Copy(client, backendConn)
	client.CloseWrite()

	<-done
}

// recoverPanic logs a panic in a connection handler, so one bad connection never stops the whole proxy.
func recoverPanic(proxyName string) {
	if recovered := recover(); recovered != nil {
		slog.Error("panic while handling a connection", "proxy", proxyName, "panic", recovered)
	}
}
