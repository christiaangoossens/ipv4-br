// Package clienthello reads the server name from a TLS ClientHello, without decrypting or answering anything.
package clienthello

import (
	"errors"
	"strings"

	"golang.org/x/crypto/cryptobyte"
)

// ErrInvalid means the input is not a well-formed ClientHello.
var ErrInvalid = errors.New("invalid ClientHello")

// extensionServerName is the server_name extension type (RFC 6066 Section 3).
const extensionServerName = 0

// parse returns the lowercase server name in a ClientHello message body (the handshake message without its
// header), or "" when the client sent none. The layout is in RFC 8446 Section 4.1.2. A DTLS ClientHello also
// has a cookie after the session ID (RFC 6347 Section 4.2.1).
func parse(body []byte, dtls bool) (string, error) {
	hello := cryptobyte.String(body)

	var sessionID, cookie, cipherSuites, compressionMethods, extensions cryptobyte.String

	if !hello.Skip(2+32) || // legacy_version and random
		!hello.ReadUint8LengthPrefixed(&sessionID) ||
		(dtls && !hello.ReadUint8LengthPrefixed(&cookie)) ||
		!hello.ReadUint16LengthPrefixed(&cipherSuites) ||
		!hello.ReadUint8LengthPrefixed(&compressionMethods) {
		return "", ErrInvalid
	}

	// Very old clients send no extensions at all.
	if hello.Empty() {
		return "", nil
	}

	if !hello.ReadUint16LengthPrefixed(&extensions) || !hello.Empty() {
		return "", ErrInvalid
	}

	for !extensions.Empty() {
		var (
			extensionType uint16
			data          cryptobyte.String
		)

		if !extensions.ReadUint16(&extensionType) || !extensions.ReadUint16LengthPrefixed(&data) {
			return "", ErrInvalid
		}

		if extensionType == extensionServerName {
			return parseServerName(data)
		}
	}

	return "", nil
}

// parseServerName returns the first host_name in a server_name extension (RFC 6066 Section 3).
func parseServerName(data cryptobyte.String) (string, error) {
	var names cryptobyte.String
	if !data.ReadUint16LengthPrefixed(&names) || !data.Empty() {
		return "", ErrInvalid
	}

	for !names.Empty() {
		var (
			nameType uint8
			name     cryptobyte.String
		)

		if !names.ReadUint8(&nameType) || !names.ReadUint16LengthPrefixed(&name) {
			return "", ErrInvalid
		}

		if nameType == 0 {
			return strings.ToLower(string(name)), nil
		}
	}

	return "", nil
}
