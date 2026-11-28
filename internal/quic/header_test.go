package quic_test

import (
	"slices"
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/quic"
)

var (
	clientID = []byte("clientid")
	serverID = []byte("serverid")

	// handshake is a long header packet from the server to the client.
	handshake = slices.Concat([]byte{0xe0, 0, 0, 0, 1, 8}, clientID, []byte{8}, serverID, []byte("payload"))

	// shortHeader is a 1-RTT packet from the client to the server.
	shortHeader = slices.Concat([]byte{0x40}, serverID, []byte("payload"))
)

func TestSourceConnectionID(t *testing.T) {
	tests := map[string]struct {
		packet []byte
		want   []byte
	}{
		"long header":         {handshake, serverID},
		"version negotiation": {slices.Concat([]byte{0x80, 0, 0, 0, 0, 8}, serverID, []byte{8}, clientID), nil},
		"short header":        {shortHeader, nil},
		"truncated":           {handshake[:20], nil},
		"empty source ID":     {[]byte{0xc0, 0, 0, 0, 1, 0, 0}, nil},
		"source ID over 20":   {slices.Concat([]byte{0xc0, 0, 0, 0, 1, 0, 21}, make([]byte, 30)), nil},
	}

	for name, test := range tests {
		if got := quic.SourceConnectionID(test.packet); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
}

func TestHasDestinationID(t *testing.T) {
	tests := map[string]struct {
		packet []byte
		id     []byte
		want   bool
	}{
		"long header":             {handshake, clientID, true},
		"long header, other ID":   {handshake, serverID, false},
		"short header":            {shortHeader, serverID, true},
		"short header, other ID":  {shortHeader, clientID, false},
		"truncated long header":   {handshake[:10], clientID, false},
		"short header, too short": {shortHeader[:4], serverID, false},
	}

	for name, test := range tests {
		if got := quic.HasDestinationID(test.packet, test.id); got != test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}
