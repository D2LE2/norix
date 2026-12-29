package api

import (
	"fmt"
	"testing"
	"time"
)

func TestClientAddress(t *testing.T) {
	trusted := parseTrustedProxies("172.16.0.0/12, 10.1.1.1, not-an-ip")
	for _, test := range []struct {
		name, peer string
		forwarded  []string
		want       string
	}{
		{"the port is not part of the client", "203.0.113.7:50111", nil, "203.0.113.7"},
		{"an unknown peer cannot choose its address", "203.0.113.7:1", []string{"1.2.3.4"}, "203.0.113.7"},
		{"behind a proxy", "172.18.0.4:1", []string{"198.51.100.9"}, "198.51.100.9"},
		{"what the client wrote is ignored", "172.18.0.4:1", []string{"1.2.3.4, 198.51.100.9"}, "198.51.100.9"},
		{"also in a separate header", "172.18.0.4:1", []string{"1.2.3.4", "198.51.100.9"}, "198.51.100.9"},
		{"two proxies", "127.0.0.1:1", []string{"1.2.3.4, 198.51.100.9, 10.1.1.1"}, "198.51.100.9"},
		{"garbage from the proxy", "127.0.0.1:1", []string{"nonsense"}, "127.0.0.1"},
		{"no header", "127.0.0.1:1", nil, "127.0.0.1"},
		{"IPv4 inside IPv6", "[::ffff:203.0.113.7]:1", nil, "203.0.113.7"},
		{"IPv6", "[2001:db8::1]:1", nil, "2001:db8::1"},
		{"no address", "", []string{"1.2.3.4"}, "unknown"},
	} {
		if got := clientAddress(test.peer, test.forwarded, trusted); got != test.want {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
	if a, b := addressGroup("2001:db8::1"), addressGroup("2001:db8::ffff"); a != b {
		t.Errorf("the same /64 has two groups: %s and %s", a, b)
	}
	if a, b := addressGroup("203.0.113.7"), addressGroup("203.0.113.8"); a == b {
		t.Error("two IPv4 clients share a group")
	}
}

func TestRateLimiterMemoryIsBounded(t *testing.T) {
	limiter := newRateLimiter(1, time.Minute)
	for i := range maxRateLimitBuckets + 100 {
		limiter.allow(fmt.Sprint(i), 1)
	}
	if got := len(limiter.buckets); got != maxRateLimitBuckets {
		t.Fatalf("buckets = %d, want %d", got, maxRateLimitBuckets)
	}
	past := time.Now().Add(-time.Second)
	for _, old := range limiter.buckets {
		old.refillAt = past
	}
	limiter.nextSweep = past
	limiter.allow("new", 1)
	if got := len(limiter.buckets); got != 1 {
		t.Fatalf("buckets after the window = %d, want 1", got)
	}
}

func TestAuthAttempts(t *testing.T) {
	attempts := newAuthAttempts()
	key := accountKey(" User@Example.com ")
	if key != accountKey("user@example.com") {
		t.Fatal("the same email has two keys")
	}
	for range 20 { // right password, code not typed yet
		if err := attempts.startAttempt(key); err != nil {
			t.Fatal(err)
		}
		attempts.refund(key)
	}
	for range authAttemptLimit {
		if err := attempts.startAttempt(key); err != nil {
			t.Fatal(err)
		}
	}
	if attempts.startAttempt(key) == nil {
		t.Fatal("the account is not locked")
	}
	if err := attempts.startAttempt(accountKey("other@example.com")); err != nil {
		t.Fatalf("another account is locked: %v", err)
	}
	attempts.buckets[key].refillAt = time.Now().Add(-time.Second)
	if err := attempts.startAttempt(key); err != nil {
		t.Fatalf("still locked after the window: %v", err)
	}
}
