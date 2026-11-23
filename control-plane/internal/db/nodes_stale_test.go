package db

import (
	"testing"
	"time"
)

func TestNodeStaleAfterDefault(t *testing.T) {
	t.Setenv("NORIX_NODE_STALE_SECS", "")
	if got := NodeStaleAfter(); got != 45*time.Second {
		t.Fatalf("got %v want 45s", got)
	}
}

func TestNodeStaleAfterOverride(t *testing.T) {
	t.Setenv("NORIX_NODE_STALE_SECS", "90")
	if got := NodeStaleAfter(); got != 90*time.Second {
		t.Fatalf("got %v want 90s", got)
	}
}

func TestNodeStaleAfterRejectsTiny(t *testing.T) {
	t.Setenv("NORIX_NODE_STALE_SECS", "2")
	if got := NodeStaleAfter(); got != 45*time.Second {
		t.Fatalf("got %v want default 45s for tiny values", got)
	}
}
