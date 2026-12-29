package db

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// previewRepo turns "owner/repo" into a part of a name. The hash keeps apart repositories that would
// look the same, such as "acme/web" and "other/web", or "acme/a.b" and "acme/a-b" (#377).
func previewRepo(repo string) string {
	repo = strings.ToLower(strings.TrimSpace(repo))
	sum := sha256.Sum256([]byte(repo))
	name := strings.Trim(notInName.ReplaceAllString(repo[strings.LastIndex(repo, "/")+1:], "-"), "-")
	if len(name) > 30 {
		name = strings.TrimRight(name[:30], "-")
	}
	if name == "" {
		name = "app"
	}
	return name + "-" + hex.EncodeToString(sum[:3])
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

// PreviewHostname builds the ephemeral PR preview host (S14).
func PreviewHostname(repo string, prNumber int32) string {
	domain := strings.Trim(NormalizeHostname(os.Getenv("NORIX_PREVIEW_DOMAIN")), ".")
	if domain == "" {
		domain = "preview.localhost"
	}
	return fmt.Sprintf("pr-%d.%s.%s", max(prNumber, 1), previewRepo(repo), domain)
}

// PreviewPublicURL returns the local edge HTTPS URL for a preview.
func PreviewPublicURL(hostname string) string {
	hostname = strings.TrimSpace(hostname)
	if hostname == "" {
		return ""
	}
	return DomainPublicURL(hostname)
}
