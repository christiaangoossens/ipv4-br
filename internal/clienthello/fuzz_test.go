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
