package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCosignIsTheOneOfTheInstaller(t *testing.T) {
	raw, err := os.ReadFile("../../../scripts/get-norix.sh")
	if err != nil {
		t.Skip("scripts are not here: ", err)
	}
	for _, want := range []string{
		"COSIGN_VERSION=" + cosignVersion + "\n",
		"amd64) want=" + cosignSHA256["amd64"] + " ",
		"arm64) want=" + cosignSHA256["arm64"] + " ",
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("get-norix.sh has another %q", want)
		}
	}
}

func TestVerifySignature(t *testing.T) {
	for url, message := range map[string]string{
		"http://example.com/bundle":  "https",
		"https://127.0.0.1:1/bundle": "download the signature",
	} {
		if err := verifySignature(t.TempDir(), "x", url, "a/b", "amd64"); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: %v", url, err)
		}
	}
}

func TestVerifySHA256File(t *testing.T) {
	dir := t.TempDir()
	sums, file := filepath.Join(dir, "sums"), filepath.Join(dir, "cp")
	hash := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	_ = os.WriteFile(file, []byte("hello"), 0o600)
	for line, ok := range map[string]bool{hash + "  cp": true, hash + "  other-cp": false, strings.Repeat("0", 64) + "  cp": false} {
		_ = os.WriteFile(sums, []byte(line+"\n"), 0o600)
		if err := verifySHA256File(sums, file, "cp"); (err == nil) != ok {
			t.Errorf("%s: %v", line, err)
		}
	}
}
