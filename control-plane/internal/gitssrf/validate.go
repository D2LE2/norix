// Package gitssrf blocks Server-Side Request Forgery via Git clone URLs (#4).
//
// Default policy: only https:// and ssh:// (plus scp-like git@host:path) are
// allowed. After DNS resolution, loopback, RFC1918, link-local, CGNAT, ULA and
// cloud-metadata-adjacent ranges are rejected unless allowlisted.
//
// NORIX_GIT_SSRF_ALLOWLIST: comma-separated hostnames and/or CIDRs that bypass
// the private-IP denylist (still require an allowed scheme).
package gitssrf

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

const AllowlistEnv = "NORIX_GIT_SSRF_ALLOWLIST"

// Resolver looks up host A/AAAA records. Tests inject fakes; production uses DefaultResolver.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// DefaultResolver is the process DNS resolver.
var DefaultResolver Resolver = net.DefaultResolver

// Policy controls validation. Zero value is fail-closed with built-in denylist.
type Policy struct {
	Resolver  Resolver
	Allowlist []string // hostnames (exact, lowercased) and/or CIDRs
}

// PolicyFromEnv builds a policy using DefaultResolver and NORIX_GIT_SSRF_ALLOWLIST.
func PolicyFromEnv() Policy {
	return Policy{
		Resolver:  DefaultResolver,
		Allowlist: parseAllowlist(os.Getenv(AllowlistEnv)),
	}
}

func parseAllowlist(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(strings.ToLower(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ValidateGitURL checks a Git remote URL under PolicyFromEnv.
func ValidateGitURL(raw string) error {
	return PolicyFromEnv().Validate(raw)
}

// Validate applies scheme + resolved-IP checks to raw.
func (p Policy) Validate(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("git url is required")
	}
	if err := checkAuthority(raw); err != nil {
		return err
	}
	host, err := extractHost(raw)
	if err != nil {
		return err
	}
	return p.validateResolvedHost(host)
}

// ValidateWebhookURL checks an http(s) notification target (#27).
// It reuses the Git SSRF denylist and NORIX_GIT_SSRF_ALLOWLIST.
// Credentials in the URL are rejected so a token cannot hide in userinfo.
func (p Policy) ValidateWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("webhook url is invalid")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https", "http":
	default:
		return fmt.Errorf("webhook url scheme %s is not allowed", parsed.Scheme)
	}
	if parsed.User != nil {
		return fmt.Errorf("webhook url must not include credentials")
	}
	host := parsed.Hostname()
	if host == "" {
		return fmt.Errorf("webhook url missing host")
	}
	return p.validateResolvedHost(host)
}

func (p Policy) validateResolvedHost(host string) error {
	if hostAllowlisted(host, p.Allowlist) {
		return nil
	}
	// Literal IP in the URL (https://127.0.0.1/… or https://[::1]/…).
	if ip := net.ParseIP(host); ip != nil {
		if err := checkIP(ip, p.Allowlist); err != nil {
			return fmt.Errorf("host %s: %w", host, err)
		}
		return nil
	}
	_, err := p.addresses(context.Background(), host)
	return err
}

// addresses looks up a name and checks every address of it.
func (p Policy) addresses(ctx context.Context, host string) (found []string, err error) {
	resolver := p.Resolver
	if resolver == nil {
		resolver = DefaultResolver
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	addrs, err := resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("dns lookup %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("dns lookup %q: no addresses", host)
	}
	for _, addr := range addrs {
		if err := checkIP(addr.IP, p.Allowlist); err != nil && !hostAllowlisted(host, p.Allowlist) {
			return nil, fmt.Errorf("host %s resolves to blocked address %s: %w", host, addr.IP, err)
		}
		address := addr.IP.String()
		if addr.IP.To4() == nil {
			address = "[" + address + "]"
		}
		found = append(found, address)
	}
	return found, nil
}

func extractHost(raw string) (string, error) {
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "https://"):
		u, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("parse git url: %w", err)
		}
		if u.Host == "" {
			return "", fmt.Errorf("git url missing host")
		}
		host := u.Hostname()
		if host == "" {
			return "", fmt.Errorf("git url missing host")
		}
		return host, nil
	case strings.HasPrefix(lower, "http://"):
		return "", fmt.Errorf("git url scheme http is not allowed (use https)")
	case strings.HasPrefix(lower, "ssh://"):
		u, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("parse git url: %w", err)
		}
		host := u.Hostname()
		if host == "" {
			return "", fmt.Errorf("git url missing host")
		}
		return host, nil
	case strings.HasPrefix(lower, "file://"), strings.HasPrefix(lower, "git://"):
		return "", fmt.Errorf("git url scheme %s is not allowed", strings.SplitN(lower, ":", 2)[0])
	case strings.Contains(raw, "://"):
		scheme := strings.SplitN(lower, "://", 2)[0]
		return "", fmt.Errorf("git url scheme %s is not allowed", scheme)
	default:
		// SCP-like: git@host:path/repo.git
		host, ok := parseSCPHost(raw)
		if !ok {
			return "", fmt.Errorf("git url must be https://, ssh://, or scp-like user@host:path")
		}
		return host, nil
	}
}

// scpAddress accepts only what git reads in the same way as Norix (#678).
var scpAddress = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*@([A-Za-z0-9][A-Za-z0-9._-]*|\[[0-9A-Fa-f:.]+\]):`)

func parseSCPHost(raw string) (string, bool) {
	match := scpAddress.FindStringSubmatch(raw)
	if match == nil {
		return "", false
	}
	return strings.Trim(match[1], "[]"), true
}

// checkAuthority refuses an address where two programs could find two different hosts.
func checkAuthority(raw string) error {
	_, rest, _ := strings.Cut(raw, "://")
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	if strings.Count(authority, "@") > 1 || strings.ContainsAny(authority, "\\ \t\r\n") {
		return fmt.Errorf("git url has a host that is not clear")
	}
	return nil
}

func hostAllowlisted(host string, allowlist []string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	for _, entry := range allowlist {
		if entry == h {
			return true
		}
	}
	return false
}

func checkIP(ip net.IP, allowlist []string) error {
	if ip == nil {
		return fmt.Errorf("nil ip")
	}
	// Normalize IPv4-mapped IPv6.
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	metadata := slices.ContainsFunc(cloudMetadata, ip.Equal)
	for _, entry := range allowlist {
		if _, network, err := net.ParseCIDR(entry); err == nil && network.Contains(ip) && !metadata {
			return nil
		}
		if parsed := net.ParseIP(entry); parsed != nil && parsed.Equal(ip) {
			return nil
		}
	}
	if blocked, reason := isBlockedIP(ip); blocked {
		return fmt.Errorf("%s", reason)
	}
	return nil
}

// cloudMetadata has the addresses of cloud providers that are inside a private range. A range in the
// allowlist does not open them, only the address itself.
var cloudMetadata = []net.IP{net.ParseIP("169.254.169.254"), net.ParseIP("169.254.170.2"),
	net.ParseIP("100.100.100.200"), net.ParseIP("fd00:ec2::254"), net.ParseIP("fd20:ce::254")}

func isBlockedIP(ip net.IP) (bool, string) {
	// NAT64 (64:ff9b::/96) takes the packet to the IPv4 address that it has inside.
	if v6 := ip.To16(); ip.To4() == nil && bytes.HasPrefix(v6, []byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}) {
		return isBlockedIP(net.IP(v6[12:]))
	}
	if ip.IsLoopback() {
		return true, "loopback addresses are not allowed"
	}
	if ip.IsUnspecified() {
		return true, "unspecified addresses are not allowed"
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true, "link-local addresses are not allowed"
	}
	if ip.IsPrivate() {
		return true, "private (RFC1918 / ULA) addresses are not allowed"
	}
	if ip.IsMulticast() {
		return true, "multicast addresses are not allowed"
	}
	// CGNAT 100.64.0.0/10 (not covered by IsPrivate in all Go versions historically;
	// keep explicit for SSRF).
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true, "shared address space (CGNAT 100.64.0.0/10) is not allowed"
		}
		// Explicit metadata / link-local neighbor (also link-local, belt-and-suspenders).
		if v4[0] == 169 && v4[1] == 254 {
			return true, "link-local / cloud metadata addresses are not allowed"
		}
	}
	return false, ""
}
