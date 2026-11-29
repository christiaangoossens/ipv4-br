package siitdc

import (
	"net"
	"os"
	"testing"
)

// TestIntegrationOutbound connects from mapped IPv6 servers to an IPv4 server, through the tun device siit0 of
// scripts/integration-test.sh. The translator keeps no state, so a mapped server can open connections to the IPv4
// internet too. The IPv4 server answers with the address it sees the client as.
func TestIntegrationOutbound(t *testing.T) {
	if os.Getenv("IPV4BR_INTEGRATION") == "" {
		t.Skip("run scripts/integration-test.sh for this test")
	}

	listener, err := net.Listen("tcp4", "192.0.2.1:7008")
	if err != nil {
		t.Fatalf("server listen: %v", err)
	}

	defer listener.Close()

	go answerWithPeer(listener)

	runTranslator(t, map[string]string{
		"198.51.100.10":     "2001:db8::1",
		"198.51.100.128/28": "2001:db8:bbbb:64::/124",
	})

	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"address mapping", "2001:db8::1", "198.51.100.10"},
		// The last 4 bits of the IPv6 address carry over: ::5 becomes .128 + 5.
		{"prefix mapping", "2001:db8:bbbb:64::5", "198.51.100.133"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// The IPv4 server 192.0.2.1 is c000:201 in hexadecimal, inside the SIIT prefix.
			answer := dialAndRead(t, test.source, "[64:ff9b:1:6449:6:1000:c000:201]:7008")

			if answer != test.want {
				t.Errorf("IPv4 server saw %q, want %q", answer, test.want)
			}
		})
	}
}
