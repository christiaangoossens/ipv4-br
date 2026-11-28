package clienthello

import (
	"errors"
	"slices"
	"testing"
)

// prefixed joins parts behind a big-endian length of size bytes, like a TLS vector.
func prefixed(size int, parts ...[]byte) []byte {
	data := slices.Concat(parts...)

	length := make([]byte, size)
	for i := range size {
		length[size-1-i] = byte(len(data) >> (8 * i))
	}

	return append(length, data...)
}

// extension returns a TLS extension of extensionType with data.
func extension(extensionType uint16, data []byte) []byte {
	return slices.Concat([]byte{byte(extensionType >> 8), byte(extensionType)}, prefixed(2, data))
}

// serverNameExtension returns a server_name extension with one host_name.
func serverNameExtension(name string) []byte {
	return extension(0, prefixed(2, []byte{0}, prefixed(2, []byte(name))))
}

// buildHello returns a ClientHello message body. Nil extensions leaves out the extensions block.
func buildHello(extensions []byte) []byte {
	body := slices.Concat(
		make([]byte, 2+32),           // legacy_version and random
		prefixed(1),                  // legacy_session_id
		prefixed(2, []byte{0x13, 1}), // cipher_suites
		prefixed(1, []byte{0}),       // legacy_compression_methods
	)

	if extensions == nil {
		return body
	}

	return append(body, prefixed(2, extensions)...)
}

func TestParse(t *testing.T) {
	alpn := extension(16, []byte{0, 3, 2, 'h', '2'})
	body := buildHello(slices.Concat(alpn, serverNameExtension("WWW.Example.com")))

	serverName, err := parse(body, false)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if serverName != "www.example.com" {
		t.Errorf("server name = %q, want the lowercase www.example.com", serverName)
	}
}

func TestParseWithoutServerName(t *testing.T) {
	for name, body := range map[string][]byte{
		"no extensions":         buildHello(nil),
		"no server_name":        buildHello(extension(16, []byte{0, 3, 2, 'h', '2'})),
		"empty extensions list": buildHello([]byte{}),
	} {
		serverName, err := parse(body, false)
		if err != nil || serverName != "" {
			t.Errorf("%s: got %q, %v, want no server name and no error", name, serverName, err)
		}
	}
}

func TestParseTruncated(t *testing.T) {
	body := buildHello(serverNameExtension("www.example.com"))

	// Cut off right before the extensions, it is a valid hello from a client without extensions.
	withoutExtensions := len(buildHello(nil))

	for length := range len(body) {
		if length == withoutExtensions {
			continue
		}

		if _, err := parse(body[:length], false); !errors.Is(err, ErrInvalid) {
			t.Fatalf("parse of %d of %d bytes: err = %v, want ErrInvalid", length, len(body), err)
		}
	}
}
