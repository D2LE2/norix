package db

import (
	"strings"
	"testing"
)

func TestSealOpenVariableRoundTrip(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ef", 32))
	t.Setenv("NORIX_ALLOW_INSECURE_DEV_SECRETS", "")

	ct, nonce, err := sealVariableValue("super-secret")
	if err != nil {
		t.Fatal(err)
	}
	if len(ct) == 0 || len(nonce) == 0 {
		t.Fatal("expected ciphertext and nonce")
	}
	got, err := openVariableValue(ct, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if got != "super-secret" {
		t.Fatalf("got %q", got)
	}
}

func TestSealRequiresKey(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", "")
	t.Setenv("NORIX_ALLOW_INSECURE_DEV_SECRETS", "")
	_, _, err := sealVariableValue("x")
	if err == nil {
		t.Fatal("expected error without key")
	}
}

func TestMaskVariableEntry(t *testing.T) {
	if MaskVariableEntry("plain", false) != "plain" {
		t.Fatal("non-secret should pass through")
	}
	if MaskVariableEntry("hidden", true) != EnvVarMaskedPlaceholder {
		t.Fatal("secret should mask")
	}
	if MaskVariableEntry("", true) != "" {
		t.Fatal("empty secret stays empty")
	}
}

func TestMaskVariableMap(t *testing.T) {
	masked := MaskVariableMap(
		map[string]string{"A": "1", "B": "secret"},
		map[string]bool{"B": true},
	)
	if masked["A"] != "1" || masked["B"] != EnvVarMaskedPlaceholder {
		t.Fatalf("got %#v", masked)
	}
}
