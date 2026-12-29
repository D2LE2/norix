package network

import (
	"reflect"
	"testing"
)

func TestParseAllowedAddresses(t *testing.T) {
	got, err := ParseAllowedAddresses([]string{" 1.1.1.1 ", "1.1.1.1/32", "10.1.2.3/8", "", "2001:db8::1", "::ffff:9.9.9.9"})
	want := []string{"1.1.1.1", "10.0.0.0/8", "2001:db8::1", "9.9.9.9"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
	for _, bad := range []string{"example.com", "1.1.1.1/33", "1.1.1.1\n flush ruleset", "fe80::1%eth0", "1.1.1"} {
		if _, err := ParseAllowedAddresses([]string{bad}); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}
