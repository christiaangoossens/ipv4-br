package proxy

import (
	"net/netip"
	"testing"
)

func TestLimiterPerClient(t *testing.T) {
	limits := newLimiter(10, 2)
	client := netip.MustParseAddr("192.0.2.1")

	for range 2 {
		if !limits.acquire(client) {
			t.Fatal("the first two connections should be allowed")
		}
	}

	if limits.acquire(client) {
		t.Fatal("a third connection from the same client should be refused")
	}

	if !limits.acquire(netip.MustParseAddr("192.0.2.2")) {
		t.Error("another client should still be allowed")
	}

	limits.release(client)

	if !limits.acquire(client) {
		t.Error("a connection should be allowed again after a release")
	}
}

func TestLimiterTotal(t *testing.T) {
	limits := newLimiter(2, 10)

	limits.acquire(netip.MustParseAddr("192.0.2.1"))
	limits.acquire(netip.MustParseAddr("192.0.2.2"))

	if limits.acquire(netip.MustParseAddr("192.0.2.3")) {
		t.Error("a connection over the total limit should be refused")
	}
}
