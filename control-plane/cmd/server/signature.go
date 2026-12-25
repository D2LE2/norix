package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The same version and hashes as scripts/get-norix.sh: a test compares them.
const cosignVersion = "v3.1.7"

var cosignSHA256 = map[string]string{
	"amd64": "51c91de4d1a42872db0067b48518175e8cb08f6c1d53c21bdc8cb1c552f53afe",
	"arm64": "c84ae4e7cf6e53144927a255cc74f160d737d916332d2e78eec681ec33b90977",
}

// verifySignature checks who built the file. SHA256SUMS comes from the same place as the file, so it only
// finds a broken download (#540).
func verifySignature(dir, file, bundleURL, repo, arch string) error {
	if os.Getenv("NORIX_SKIP_COSIGN") == "1" {
		fmt.Fprintln(os.Stderr, "warning: NORIX_SKIP_COSIGN=1: the signature is not checked")
		return nil
	}
	bundle := filepath.Join(dir, "bundle")
	if err := downloadFile(bundleURL, bundle); err != nil {
		return fmt.Errorf("download the signature: %w", err)
	}
	cosign, err := findCosign(dir, arch)
	if err != nil {
		return err
	}
	cmd := exec.Command(cosign, "verify-blob", "--bundle", bundle,
		"--certificate-identity-regexp", envOr("NORIX_COSIGN_IDENTITY_REGEXP",
			"^https://github[.]com/"+repo+"/[.]github/workflows/release[.]yml@.*"),
		"--certificate-oidc-issuer", envOr("NORIX_COSIGN_OIDC_ISSUER", "https://token.actions.githubusercontent.com"),
		file)
	cmd.Env = append(os.Environ(), "HOME="+dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the signature is not valid: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

// findCosign returns the installed cosign, or downloads a fixed version whose hash is in this file.
func findCosign(dir, arch string) (string, error) {
	if path, err := exec.LookPath("cosign"); err == nil {
		return path, nil
	}
	fmt.Printf("downloading cosign %s to check the signature (about 100 MB, removed at the end)\n", cosignVersion)
	path := filepath.Join(dir, "cosign")
	url := fmt.Sprintf("https://github.com/sigstore/cosign/releases/download/%s/cosign-linux-%s", cosignVersion, arch)
	if err := downloadFile(url, path); err != nil {
		return "", fmt.Errorf("download cosign: %w", err)
	}
	got, err := fileSHA256(path)
	if err != nil {
		return "", err
	}
	if got != cosignSHA256[arch] {
		return "", fmt.Errorf("the cosign that was downloaded is not the expected one")
	}
	return path, os.Chmod(path, 0o700)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
