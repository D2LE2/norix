package db

import (
	"testing"
)

func TestMergeWithStrictConflict(t *testing.T) {
	t.Setenv("NORIX_ENV_STRICT", "1")
	base := map[string]string{"API_URL": "https://a"}
	_, err := mergeWithStrict(base, map[string]string{"API_URL": "https://b"}, "refs")
	if err == nil {
		t.Fatal("expected conflict error")
	}
}

func TestMergeWithStrictSameValueOK(t *testing.T) {
	t.Setenv("NORIX_ENV_STRICT", "1")
	base := map[string]string{"API_URL": "https://a"}
	got, err := mergeWithStrict(base, map[string]string{"API_URL": "https://a"}, "refs")
	if err != nil {
		t.Fatalf("same value should not conflict: %v", err)
	}
	if got["API_URL"] != "https://a" {
		t.Fatalf("got %q", got["API_URL"])
	}
}

func TestMergeWithStrictDisabled(t *testing.T) {
	t.Setenv("NORIX_ENV_STRICT", "0")
	base := map[string]string{"API_URL": "https://a"}
	got, err := mergeWithStrict(base, map[string]string{"API_URL": "https://b"}, "refs")
	if err != nil {
		t.Fatalf("non-strict should allow overwrite: %v", err)
	}
	if got["API_URL"] != "https://b" {
		t.Fatalf("got %q", got["API_URL"])
	}
}
