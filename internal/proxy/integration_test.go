package proxy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"net"
	"os"
	"testing"
	"time"

	"github.com/christiaangoossens/ipv4-br/internal/config"
)

// integrationConfig sets a resolver so lookups use Go's own resolver, which reads the hosts file of
// scripts/integration-test.sh before it would ever ask that server.
const integrationConfig = `
resolver: "[2001:db8::53]:53"
proxy_source: 64:ff9b:1:6449:6:2001::/96
proxies:
  - name: test
    listen: [192.0.2.100]
    tls: [8443]
    http: [8080]
    udp: [8443]
    backends: [2001:db8::/48]
`

// TestIntegration runs a TLS connection from a client through the proxy to a backend: the server name, the
// name lookup, the policy, the NAT46 source address and the copying in both directions, with a half-close.
// It needs the namespaces of scripts/integration-test.sh.
func TestIntegration(t *testing.T) {
	if os.Getenv("IPV4BR_INTEGRATION") == "" {
		t.Skip("run scripts/integration-test.sh for this test")
	}

	startEchoBackend(t, "[2001:db8::1]:8443")
	startRun(t, integrationConfig)

	conn := dialUntilListening(t, "192.0.2.1", "192.0.2.100:8443", "www.example.com")
	defer conn.Close()

	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Close our sending side only: the backend answers after it sees the end of our data.
	if err := conn.CloseWrite(); err != nil {
		t.Fatalf("closing TLS for writing: %v", err)
	}

	if err := conn.NetConn().(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatalf("closing TCP for writing: %v", err)
	}

	answer, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading the backend's answer: %v", err)
	}

	// The client connects from 192.0.2.1, which is c000:201 in hexadecimal.
	if want := "64:ff9b:1:6449:6:2001:c000:201 ping"; string(answer) != want {
		t.Errorf("backend answered %q, want %q", answer, want)
	}
}

// startRun runs the proxy with the given config until the test ends.
func startRun(t *testing.T, yaml string) {
	t.Helper()

	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("config: %v", err)
	}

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

// dialUntilListening connects from source to address with TLS and serverName, and retries while the proxy is
// still starting.
func dialUntilListening(t *testing.T, source, address, serverName string) *tls.Conn {
	t.Helper()

	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(source)}},
		Config:    &tls.Config{ServerName: serverName, InsecureSkipVerify: true},
	}

	for range 50 {
		conn, err := dialer.Dial("tcp4", address)
		if err == nil {
			return conn.(*tls.Conn)
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("could not connect to %s", address)

	return nil
}

// startEchoBackend serves TLS on address. It reads until the client closes its sending side, then answers with
// the source address it saw and the data it got.
func startEchoBackend(t *testing.T, address string) {
	t.Helper()

	listener, err := tls.Listen("tcp6", address, &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}})
	if err != nil {
		t.Fatalf("backend listen: %v", err)
	}

	t.Cleanup(func() { listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			data, _ := io.ReadAll(conn)
			source := conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr()

			conn.Write([]byte(source.String() + " " + string(data)))
			conn.Close()
		}
	}()
}

// selfSigned returns a throwaway certificate for the test backend.
func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generating key: %v", err)
	}

	template := &x509.Certificate{SerialNumber: big.NewInt(1)}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("creating certificate: %v", err)
	}

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
