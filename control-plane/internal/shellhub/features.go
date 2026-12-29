package shellhub

import (
	"os"
	"strings"
)

func envTruthy(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// Enabled reports whether NORIX_WEB_SHELL is on (default off).
func Enabled() bool {
	return envTruthy("NORIX_WEB_SHELL")
}

// HostShellEnabled reports whether host (node) shells are allowed.
func HostShellEnabled() bool {
	return Enabled() && envTruthy("NORIX_NODE_HOST_SHELL")
}

// AuditIO reports whether full PTY I/O should be audited (default off).
func AuditIO() bool {
	return envTruthy("NORIX_SHELL_AUDIT_IO")
}

// AllowlistedShell returns a safe shell path or empty if rejected.
func AllowlistedShell(requested string) string {
	s := strings.TrimSpace(requested)
	if s == "" {
		return "/bin/sh"
	}
	switch s {
	case "/bin/sh", "/bin/bash", "/bin/ash", "sh", "bash", "ash":
		if !strings.HasPrefix(s, "/") {
			return "/bin/" + s
		}
		return s
	default:
		return ""
	}
}
