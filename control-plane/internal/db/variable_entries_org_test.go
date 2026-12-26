package db

import "testing"

func TestResolveSharedVariablePlain(t *testing.T) {
	t.Run("new requires value", func(t *testing.T) {
		if _, err := resolveSharedVariablePlain("", "", true); err == nil {
			t.Fatal("expected error")
		}
		if _, err := resolveSharedVariablePlain("", EnvVarMaskedPlaceholder, true); err == nil {
			t.Fatal("masked placeholder on new key")
		}
	})
	t.Run("mask keeps existing", func(t *testing.T) {
		got, err := resolveSharedVariablePlain("secret", EnvVarMaskedPlaceholder, false)
		if err != nil || got != "secret" {
			t.Fatalf("got %q err %v", got, err)
		}
	})
	t.Run("plain update", func(t *testing.T) {
		got, err := resolveSharedVariablePlain("old", "new", false)
		if err != nil || got != "new" {
			t.Fatalf("got %q err %v", got, err)
		}
	})
}
