// Package quictest builds the first packets a QUIC client sends, for tests. Only tests import it.
package quictest

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"slices"

	"github.com/christiaangoossens/ipv4-br/internal/quic"
)

// The QUIC versions with their Initial packet protection: RFC 9001 Section 5.2 and RFC 9369 Section 3.
const (
	Version1 = 0x00000001
	Version2 = 0x6b3343cf
)

// ClientHello returns a real ClientHello for serverName, as crypto/tls sends it over QUIC: the handshake
// message with its 4-byte header. An empty serverName or an IP address leaves out the server name. It only
// offers X25519, so it fits one packet: the captures in testdata have the bigger, post-quantum ones.
func ClientHello(serverName string) []byte {
	conn := tls.QUICClient(&tls.QUICConfig{TLSConfig: &tls.Config{
		ServerName:         serverName,
		InsecureSkipVerify: true,
		NextProtos:         []string{"h3"},
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519},
	}})
	defer conn.Close()

	conn.SetTransportParameters(nil)
	if err := conn.Start(context.Background()); err != nil {
		panic(err)
	}

	var hello []byte

	for event := conn.NextEvent(); event.Kind != tls.QUICNoEvent; event = conn.NextEvent() {
		if event.Kind == tls.QUICWriteData && event.Level == tls.QUICEncryptionLevelInitial {
			hello = append(hello, event.Data...)
		}
	}

	return hello
}

// Initials splits hello over client Initial packets with at most chunk bytes of it each, padded to fill a
// 1200-byte datagram, as a real client sends a ClientHello that doesn't fit one packet.
func Initials(version uint32, destinationID, hello []byte, chunk int) [][]byte {
	var packets [][]byte

	for offset := 0; offset < len(hello); offset += chunk {
		data := hello[offset:min(offset+chunk, len(hello))]
		payload := Pad(destinationID, Crypto(offset, data))

		packets = append(packets, Initial(version, destinationID, uint32(len(packets)), payload))
	}

	return packets
}

// Crypto returns a CRYPTO frame (RFC 9000 Section 19.6) with data at offset.
func Crypto(offset int, data []byte) []byte {
	frame := []byte{0x06}
	frame = appendVarint(frame, offset)
	frame = appendVarint(frame, len(data))

	return append(frame, data...)
}

// Pad adds PADDING frames to payload, so its Initial packet fills a 1200-byte datagram.
func Pad(destinationID, payload []byte) []byte {
	headerLength := 1 + 4 + 1 + len(destinationID) + 1 + 1 + 2 + 4
	size := quic.MinInitialSize - headerLength - 16

	if len(payload) >= size {
		return payload
	}

	return append(payload, make([]byte, size-len(payload))...)
}

// Initial returns a protected client Initial packet (RFC 9000 Section 17.2.2), like the samples in RFC 9001
// and RFC 9369 Appendix A.2: no Source Connection ID, no token, a 2-byte Length and a 4-byte packet number.
func Initial(version uint32, destinationID []byte, packetNumber uint32, payload []byte) []byte {
	return InitialWithToken(version, destinationID, nil, packetNumber, payload)
}

// InitialWithToken returns an Initial like Initial, with a token of under 64 bytes from an earlier connection.
func InitialWithToken(version uint32, destinationID, token []byte, packetNumber uint32, payload []byte) []byte {
	aead, iv, headerKey := clientKeys(version, destinationID)

	// Long header with the fixed bit and a 4-byte packet number. The Initial type is 0 in version 1, 1 in version 2.
	first := byte(0xc3)
	if version == Version2 {
		first = 0xd3
	}

	header := []byte{first}
	header = binary.BigEndian.AppendUint32(header, version)
	header = append(header, byte(len(destinationID)))
	header = append(header, destinationID...)
	header = append(header, 0, byte(len(token)))
	header = append(header, token...)
	header = binary.BigEndian.AppendUint16(header, 0x4000|uint16(4+len(payload)+aead.Overhead()))

	packetNumberOffset := len(header)
	header = binary.BigEndian.AppendUint32(header, packetNumber)

	nonce := slices.Clone(iv)
	for i := range 4 {
		nonce[len(nonce)-4+i] ^= header[packetNumberOffset+i]
	}

	packet := aead.Seal(slices.Clone(header), nonce, payload, header)

	mask := make([]byte, aes.BlockSize)
	headerKey.Encrypt(mask, packet[packetNumberOffset+4:packetNumberOffset+4+aes.BlockSize])

	packet[0] ^= mask[0] & 0x0f
	for i := range 4 {
		packet[packetNumberOffset+i] ^= mask[1+i]
	}

	return packet
}

// clientKeys derives the client's Initial packet protection (RFC 9001 Section 5.2, RFC 9369 Section 3.3).
func clientKeys(version uint32, destinationID []byte) (cipher.AEAD, []byte, cipher.Block) {
	salt, labelPrefix := fromHex("38762cf7f55934b34d179ae6a4c80cadccbb7f0a"), "quic "
	if version == Version2 {
		salt, labelPrefix = fromHex("0dede3def700a6db819381be6e269dcbf9bd2ed9"), "quicv2 "
	}

	initialSecret, _ := hkdf.Extract(sha256.New, destinationID, salt)
	clientSecret := expandLabel(initialSecret, "client in", sha256.Size)

	block, _ := aes.NewCipher(expandLabel(clientSecret, labelPrefix+"key", 16))
	aead, _ := cipher.NewGCM(block)
	headerKey, _ := aes.NewCipher(expandLabel(clientSecret, labelPrefix+"hp", 16))

	return aead, expandLabel(clientSecret, labelPrefix+"iv", 12), headerKey
}

// expandLabel is HKDF-Expand-Label from RFC 8446 Section 7.1, with an empty context.
func expandLabel(secret []byte, label string, length int) []byte {
	info := binary.BigEndian.AppendUint16(nil, uint16(length))
	info = append(info, byte(len("tls13 "+label)))
	info = append(info, "tls13 "+label...)
	info = append(info, 0)

	key, _ := hkdf.Expand(sha256.New, secret, string(info), length)

	return key
}

// appendVarint appends value as a 4-byte variable-length integer (RFC 9000 Section 16). Except for frame types,
// QUIC allows the longer encodings.
func appendVarint(data []byte, value int) []byte {
	return binary.BigEndian.AppendUint32(data, 0x80000000|uint32(value))
}
