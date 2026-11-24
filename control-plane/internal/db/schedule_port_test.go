package db

import (
	"strings"
	"testing"
)

func TestHostPortRangeAvoidsLabAndWasmBands(t *testing.T) {
	// Multinode / chaos lab CP publishes on host 18080; Wasm listens 19000–19999.
	if HostPortMin < 20000 {
		t.Fatalf("HostPortMin=%d; want >= 20000 to clear lab CP + Wasm bands", HostPortMin)
	}
	if HostPortMax <= HostPortMin {
		t.Fatalf("HostPortMax=%d must be > HostPortMin=%d", HostPortMax, HostPortMin)
	}
	if HostPortMin <= 19999 && HostPortMax >= 19000 {
		t.Fatalf("host port range [%d,%d] overlaps Wasm 19000–19999", HostPortMin, HostPortMax)
	}
}

func TestHostPortNeedsRealloc(t *testing.T) {
	cases := []struct {
		port int32
		want bool
	}{
		{0, true},
		{18080, true},
		{18081, true},
		{19999, true},
		{20000, false},
		{25000, false},
		{28999, false},
		{29000, true},
	}
	for _, tc := range cases {
		if got := HostPortNeedsRealloc(tc.port); got != tc.want {
			t.Fatalf("HostPortNeedsRealloc(%d)=%v want %v", tc.port, got, tc.want)
		}
	}
}

func TestReserveOrAllocateHostPortRejectsOutOfRange(t *testing.T) {
	// preferred validation is pure before DB; out-of-range must fail without a pool.
	_, err := ReserveOrAllocateHostPort(t.Context(), nil, "00000000-0000-0000-0000-000000000001", 18080)
	if err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("expected out of range for 18080, got %v", err)
	}
	_, err = ReserveOrAllocateHostPort(t.Context(), nil, "00000000-0000-0000-0000-000000000001", 30000)
	if err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("expected out of range for 30000, got %v", err)
	}
}
