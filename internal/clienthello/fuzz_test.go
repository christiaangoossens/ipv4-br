package clienthello

import (
	"bytes"
	"crypto/tls"
	"testing"
)

func FuzzReadServerName(f *testing.F) {
	record := captureHello(f, &tls.Config{ServerName: "www.example.com", NextProtos: []string{"h2"}})

	f.Add(record)
	f.Add(splitRecords(record, 7))

	f.Fuzz(func(t *testing.T, input []byte) {
		ReadServerName(bytes.NewReader(input))
	})
}

func FuzzDTLSHello(f *testing.F) {
	for _, datagram := range readDatagrams(f, "testdata/openssl-3.3-dtls-mtu256.hex") {
		f.Add(datagram)
	}

	f.Fuzz(func(t *testing.T, input []byte) {
		var hello DTLSHello

		hello.Add(input)
		hello.Add(input)
	})
}
