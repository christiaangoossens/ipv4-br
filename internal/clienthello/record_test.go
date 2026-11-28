package clienthello

import (
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
)

// captureHello returns the first TLS record a crypto/tls client sends with config: its ClientHello.
func captureHello(t testing.TB, config *tls.Config) []byte {
	t.Helper()

	clientSide, serverSide := net.Pipe()
	defer serverSide.Close()

	go func() {
		tls.Client(clientSide, config).Handshake()
		clientSide.Close()
	}()

	header := make([]byte, 5)
	if _, err := io.ReadFull(serverSide, header); err != nil {
		t.Fatalf("reading record header: %v", err)
	}

	fragment := make([]byte, int(header[3])<<8|int(header[4]))
	if _, err := io.ReadFull(serverSide, fragment); err != nil {
		t.Fatalf("reading record: %v", err)
	}

	return append(header, fragment...)
}

// splitRecords cuts the handshake message in record into records of at most size bytes.
func splitRecords(record []byte, size int) []byte {
	var records []byte

	for message := record[5:]; len(message) > 0; {
		fragment := message[:min(size, len(message))]
		message = message[len(fragment):]

		records = append(records, 22, 3, 1, byte(len(fragment)>>8), byte(len(fragment)))
		records = append(records, fragment...)
	}

	return records
}

func TestReadServerNameFromGoClient(t *testing.T) {
	record := captureHello(t, &tls.Config{ServerName: "www.example.com", NextProtos: []string{"h2"}})

	serverName, err := ReadServerName(bytes.NewReader(record))
	if err != nil {
		t.Fatalf("ReadServerName: %v", err)
	}

	if serverName != "www.example.com" {
		t.Errorf("server name = %q", serverName)
	}
}

func TestReadServerNameWithoutServerName(t *testing.T) {
	record := captureHello(t, &tls.Config{InsecureSkipVerify: true})

	serverName, err := ReadServerName(bytes.NewReader(record))
	if err != nil {
		t.Fatalf("ReadServerName: %v", err)
	}

	if serverName != "" {
		t.Errorf("server name = %q, want none", serverName)
	}
}

func TestReadServerNameAcrossRecords(t *testing.T) {
	record := captureHello(t, &tls.Config{ServerName: "www.example.com"})

	for _, size := range []int{1, 3, 100} {
		serverName, err := ReadServerName(bytes.NewReader(splitRecords(record, size)))
		if err != nil {
			t.Fatalf("records of %d bytes: %v", size, err)
		}

		if serverName != "www.example.com" {
			t.Errorf("records of %d bytes: server name = %q", size, serverName)
		}
	}
}

func TestReadServerNameLeavesTheRestUnread(t *testing.T) {
	record := captureHello(t, &tls.Config{ServerName: "www.example.com"})
	stream := bytes.NewReader(append(record, "rest"...))

	if _, err := ReadServerName(stream); err != nil {
		t.Fatalf("ReadServerName: %v", err)
	}

	rest, _ := io.ReadAll(stream)
	if string(rest) != "rest" {
		t.Errorf("left %q unread, want %q", rest, "rest")
	}
}

func TestReadServerNameRejects(t *testing.T) {
	tests := map[string]struct {
		input       []byte
		wantInvalid bool
	}{
		"not a handshake":     {[]byte{23, 3, 1, 0, 1, 1}, true},
		"not a ClientHello":   {[]byte{22, 3, 1, 0, 4, 2, 0, 0, 0}, true},
		"empty record":        {[]byte{22, 3, 1, 0, 0}, true},
		"oversized record":    {[]byte{22, 3, 1, 0x40, 0x01}, true},
		"oversized handshake": {[]byte{22, 3, 1, 0, 4, 1, 0x01, 0, 0}, true},
		"HTTP instead of TLS": {[]byte("GET / HTTP/1.1\r\n\r\n"), true},

		// The stream ends early: a read error, not an invalid hello.
		"truncated record": {[]byte{22, 3, 1, 0, 10, 1}, false},
	}

	for name, test := range tests {
		_, err := ReadServerName(bytes.NewReader(test.input))
		if err == nil {
			t.Errorf("%s: ReadServerName succeeded, want an error", name)
		}

		if errors.Is(err, ErrInvalid) != test.wantInvalid {
			t.Errorf("%s: err = %v, want ErrInvalid: %v", name, err, test.wantInvalid)
		}
	}
}
