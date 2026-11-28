package proxy

import (
	"bufio"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestReadHost(t *testing.T) {
	tests := map[string]struct {
		request string
		want    string
	}{
		"Host header":   {"GET / HTTP/1.1\r\nHost: www.example.com\r\n\r\n", "www.example.com"},
		"with a port":   {"GET / HTTP/1.1\r\nHost: www.example.com:8080\r\n\r\n", "www.example.com"},
		"uppercase":     {"GET / HTTP/1.1\r\nHost: WWW.Example.COM\r\n\r\n", "www.example.com"},
		"IPv6 address":  {"GET / HTTP/1.1\r\nHost: [2001:db8::1]:80\r\n\r\n", "2001:db8::1"},
		"without Host":  {"GET / HTTP/1.0\r\n\r\n", ""},
		"with a body":   {"POST / HTTP/1.1\r\nHost: www.example.com\r\nContent-Length: 4\r\n\r\nping", "www.example.com"},
		"absolute form": {"GET http://www.example.com/ HTTP/1.1\r\nHost: www.example.org\r\n\r\n", "www.example.com"},
	}

	for name, test := range tests {
		got, err := readHost(strings.NewReader(test.request))
		if err != nil || got != test.want {
			t.Errorf("%s: got %q, %v, want %q", name, got, err, test.want)
		}
	}

	if _, err := readHost(strings.NewReader("\x16\x03\x01\x00\x05hello")); err == nil {
		t.Error("TLS instead of HTTP: no error")
	}
}

func TestHTTPRefusesClients(t *testing.T) {
	for name, request := range map[string]string{
		"no Host":          "GET / HTTP/1.0\r\n\r\n",
		"Host not allowed": "GET / HTTP/1.1\r\nHost: www.example.org\r\n\r\n",
	} {
		conn, err := net.Dial("tcp4", startTCP(t, newTestFrontend(), true))
		if err != nil {
			t.Fatalf("dial: %v", err)
		}

		defer conn.Close()

		conn.Write([]byte(request))

		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil || response.StatusCode != http.StatusMisdirectedRequest {
			t.Errorf("%s: got %v, %v, want 421 Misdirected Request", name, response, err)
		}
	}
}
