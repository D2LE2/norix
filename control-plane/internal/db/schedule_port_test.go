package db

import "testing"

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
