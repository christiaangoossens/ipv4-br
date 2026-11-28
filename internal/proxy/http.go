package proxy

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
)

// responseMisdirected is a 421 Misdirected Request (RFC 9110 Section 15.5.20), for HTTP clients without a usable
// host.
var responseMisdirected = []byte("HTTP/1.1 421 Misdirected Request\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")

// readHost reads an HTTP/1 request head and returns its host in lowercase without the port, or "" when there is
// none. A request in absolute form names its host in the request line, which wins over the Host header (RFC 9112
// Section 3.2.2).
func readHost(r io.Reader) (string, error) {
	request, err := http.ReadRequest(bufio.NewReader(r))
	if err != nil {
		return "", err
	}

	host := request.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}

	return strings.ToLower(host), nil
}
