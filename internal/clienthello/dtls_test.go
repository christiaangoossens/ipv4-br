package clienthello

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDTLSHelloRealClients reads the first datagrams real clients send to www.example.com, one hex line each,
// captured with a UDP socket. The mtu256 capture splits the ClientHello over two datagrams.
func TestDTLSHelloRealClients(t *testing.T) {
	files, _ := filepath.Glob("testdata/*-dtls*.hex")
	if len(files) == 0 {
		t.Fatal("no captured clients in testdata")
	}

	for _, file := range files {
		datagrams := readDatagrams(t, file)

		var hello DTLSHello

		for i, datagram := range datagrams {
			serverName, done, err := hello.Add(datagram)
			if err != nil {
				t.Fatalf("%s: datagram %d: %v", file, i, err)
			}

			last := i == len(datagrams)-1
			if done != last || (last && serverName != "www.example.com") {
				t.Errorf("%s: datagram %d: got %q, %v", file, i, serverName, done)
			}
		}
	}
}

func TestDTLSHelloFragments(t *testing.T) {
	body := opensslBody(t)

	// Out of order, overlapping, a repeat, two fragments in one record, and two records in one datagram.
	datagrams := [][]byte{
		dtlsRecord(0, dtlsFragment(body, 100, len(body))),
		dtlsRecord(0, slices.Concat(dtlsFragment(body, 60, 80), dtlsFragment(body, 80, 100))),
		dtlsRecord(0, dtlsFragment(body, 50, 120)),
		slices.Concat(dtlsRecord(0, dtlsFragment(body, 50, 120)), dtlsRecord(0, dtlsFragment(body, 0, 60))),
	}

	var hello DTLSHello

	for i, datagram := range datagrams {
		serverName, done, err := hello.Add(datagram)
		if err != nil {
			t.Fatalf("datagram %d: %v", i, err)
		}

		last := i == len(datagrams)-1
		if done != last || (last && serverName != "www.example.com") {
			t.Errorf("datagram %d: got %q, %v", i, serverName, done)
		}
	}
}

func TestDTLSHelloWithCookie(t *testing.T) {
	// After a HelloVerifyRequest, the client repeats its ClientHello with the server's cookie, which comes right
	// after the empty session ID at byte 34.
	body := opensslBody(t)
	withCookie := slices.Concat(body[:35], []byte{4, 'a', 'b', 'c', 'd'}, body[36:])

	var hello DTLSHello

	serverName, done, err := hello.Add(dtlsRecord(0, dtlsFragment(withCookie, 0, len(withCookie))))
	if err != nil || !done || serverName != "www.example.com" {
		t.Errorf("got %q, %v, %v, want www.example.com", serverName, done, err)
	}
}

func TestDTLSHelloWithEarlyData(t *testing.T) {
	// A DTLS 1.3 client can send encrypted early data after its ClientHello, in a record with the short
	// "unified" header (RFC 9147 Section 4).
	body := opensslBody(t)
	earlyData := []byte{0x2c, 0, 0, 0, 4, 1, 2, 3, 4}

	var hello DTLSHello

	serverName, done, err := hello.Add(slices.Concat(dtlsRecord(0, dtlsFragment(body, 0, len(body))), earlyData))
	if err != nil || !done || serverName != "www.example.com" {
		t.Errorf("got %q, %v, %v, want www.example.com", serverName, done, err)
	}
}

func TestDTLSHelloRejects(t *testing.T) {
	body := opensslBody(t)
	whole := dtlsFragment(body, 0, len(body))

	applicationData := dtlsRecord(0, whole)
	applicationData[0] = 23

	serverHello := slices.Clone(whole)
	serverHello[0] = 2

	pastLength := dtlsFragment(body, 0, len(body))
	pastLength[8]++

	otherLength := dtlsFragment(body, 0, 10)
	otherLength[3]++

	for name, datagrams := range map[string][][]byte{
		"truncated record":     {dtlsRecord(0, whole)[:20]},
		"application data":     {applicationData},
		"encrypted":            {dtlsRecord(1, whole)},
		"not a ClientHello":    {dtlsRecord(0, serverHello)},
		"fragment past length": {dtlsRecord(0, pastLength)},
		"lengths disagree":     {dtlsRecord(0, dtlsFragment(body, 10, 20)), dtlsRecord(0, otherLength)},
		"truncated handshake":  {dtlsRecord(0, whole[:8])},
		"invalid ClientHello":  {dtlsRecord(0, dtlsFragment(body[:40], 0, 40))},
	} {
		var (
			hello DTLSHello
			err   error
		)

		for _, datagram := range datagrams {
			_, _, err = hello.Add(datagram)
		}

		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// readDatagrams reads a file with one hex datagram per line.
func readDatagrams(t testing.TB, file string) [][]byte {
	t.Helper()

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	var datagrams [][]byte

	for line := range strings.FieldsSeq(string(data)) {
		datagram, err := hex.DecodeString(line)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}

		datagrams = append(datagrams, datagram)
	}

	return datagrams
}

// opensslBody returns the ClientHello body of the openssl capture, after its record and handshake headers.
func opensslBody(t testing.TB) []byte {
	return readDatagrams(t, "testdata/openssl-3.3-dtls.hex")[0][13+12:]
}

// dtlsRecord returns a DTLS handshake record (RFC 6347 Section 4.1) in epoch with fragment.
func dtlsRecord(epoch byte, fragment []byte) []byte {
	header := []byte{22, 0xfe, 0xfd, 0, epoch, 0, 0, 0, 0, 0, 0, byte(len(fragment) >> 8), byte(len(fragment))}

	return append(header, fragment...)
}

// dtlsFragment returns the bytes start to end of a ClientHello body as a DTLS handshake fragment (RFC 6347
// Section 4.2.2).
func dtlsFragment(body []byte, start, end int) []byte {
	header := []byte{1}
	header = append(header, uint24(len(body))...)
	header = append(header, 0, 0)
	header = append(header, uint24(start)...)
	header = append(header, uint24(end-start)...)

	return append(header, body[start:end]...)
}

func uint24(value int) []byte {
	return []byte{byte(value >> 16), byte(value >> 8), byte(value)}
}
