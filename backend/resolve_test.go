package backend

import (
	"net"
	"net/netip"
	"testing"
)

func TestFullyQualified(t *testing.T) {
	tests := map[string]string{
		"intranet":         "intranet.",
		"www.example.com":  "www.example.com.",
		"www.example.com.": "www.example.com.",
		"2001:db8::1":      "2001:db8::1",
		"fe80::1%eth0":     "fe80::1%eth0",
	}

	for hostname, want := range tests {
		if got := fullyQualified(hostname); got != want {
			t.Errorf("fullyQualified(%q) = %q, want %q", hostname, got, want)
		}
	}
}

// startFakeDNS answers every query with a single AAAA record for answer, and returns its address.
func startFakeDNS(t *testing.T, answer netip.Addr) netip.AddrPort {
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	t.Cleanup(func() { conn.Close() })

	go func() {
		buffer := make([]byte, 512)

		for {
			n, from, err := conn.ReadFromUDPAddrPort(buffer)
			if err != nil {
				return
			}

			if reply, ok := aaaaReply(buffer[:n], answer); ok {
				conn.WriteToUDPAddrPort(reply, from)
			}
		}
	}()

	return conn.LocalAddr().(*net.UDPAddr).AddrPort()
}

// aaaaReply builds the response to query with one AAAA answer, or false if the query is malformed.
func aaaaReply(query []byte, answer netip.Addr) ([]byte, bool) {
	const headerLength = 12

	end := headerLength
	for end < len(query) && query[end] != 0 {
		end += int(query[end]) + 1
	}

	end += 1 + 4 // the root label, then type and class
	if end > len(query) {
		return nil, false
	}

	reply := append([]byte{}, query[:2]...)                   // ID
	reply = append(reply, 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0) // response with recursion, 1 question, 1 answer
	reply = append(reply, query[headerLength:end]...)         // the question
	reply = append(reply, 0xc0, headerLength, 0, 28, 0, 1)    // name pointer, AAAA, IN
	reply = append(reply, 0, 0, 0, 60, 0, 16)                 // TTL 60, 16 bytes of data

	address := answer.As16()

	return append(reply, address[:]...), true
}
