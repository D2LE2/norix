package db

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxCredential is a key for an API that the node adds to the calls of a sandbox (#435). The sandbox asks
// http://<host>.norix:4180 and never has the key. agent/src/sandbox_broker.rs does it.
type SandboxCredential struct {
	Host   string   `json:"host"`
	Header string   `json:"header"`
	Allow  []string `json:"allow"`
	Value  string   `json:"-"`
}

// NodeCredential is with its value, and only for the node.
type NodeCredential struct {
	SandboxCredential
	Value string `json:"value"`
	Hold  bool   `json:"hold,omitempty"` // Each use waits for a person, or for the yes that is still good (#490).
}

func ForNode(credentials []SandboxCredential) []NodeCredential {
	out := []NodeCredential{}
	for _, it := range credentials {
		out = append(out, NodeCredential{SandboxCredential: it, Value: it.Value})
	}
	return out
}

const maxCredentials = 16

var (
	credentialHeader = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	credentialRule   = regexp.MustCompile(`^(\*|[A-Z]{3,10}) /[^\s*]*\*?$`)
	// The connection needs them, or they choose another site.
	notForCredentials = []string{"host", "connection", "content-length", "transfer-encoding", "te", "trailer", "upgrade", "proxy-authorization", "proxy-connection", "keep-alive"}
)

// CredentialName is the host without its scheme and its port, as it is in the address that the sandbox uses.
func CredentialName(host string) string {
	_, rest, found := strings.Cut(host, "://")
	if !found {
		rest = host
	}
	name, _, _ := strings.Cut(rest, ":")
	return name
}

// normalizeCredentials checks them. One without a value has to be there already: known has the values by host.
func normalizeCredentials(credentials []SandboxCredential, known map[string]string) ([]SandboxCredential, error) {
	bad := func(format string, args ...any) ([]SandboxCredential, error) {
		return nil, fmt.Errorf("%w: "+format, append([]any{ErrInvalidSandbox}, args...)...)
	}
	if len(credentials) > maxCredentials {
		return bad("a sandbox can have at most %d credentials", maxCredentials)
	}
	out := []SandboxCredential{}
	for _, it := range credentials {
		it.Host = strings.ToLower(strings.TrimSpace(it.Host))
		it.Header = firstNonEmpty(strings.TrimSpace(it.Header), "Authorization")
		scheme, rest, found := strings.Cut(it.Host, "://")
		if !found {
			scheme, rest = "https", it.Host
		}
		it.Host = rest
		if scheme == "http" {
			it.Host = "http://" + rest
		}
		name, port, withPort := strings.Cut(rest, ":")
		if number, err := strconv.ParseUint(port, 10, 16); withPort && (err != nil || number == 0) || scheme != "https" && scheme != "http" {
			return bad("the host of a credential is like api.example.com")
		}
		if _, err := netip.ParseAddr(name); err == nil || !sandboxDomain(name) {
			return bad("the host of a credential is a name like api.example.com, and not %q", it.Host)
		}
		if !credentialHeader.MatchString(it.Header) || slices.Contains(notForCredentials, strings.ToLower(it.Header)) {
			return bad("%q cannot be the header of a credential", it.Header)
		}
		for i, rule := range it.Allow {
			way, path, _ := strings.Cut(strings.TrimSpace(rule), " ")
			it.Allow[i] = strings.ToUpper(way) + " " + strings.TrimSpace(path)
			if !credentialRule.MatchString(it.Allow[i]) {
				return bad("what a credential allows is like \"POST /v1/chat/*\", and not %q", rule)
			}
		}
		if len(it.Allow) > 50 {
			return bad("a credential can have at most 50 rules")
		}
		if it.Allow == nil {
			it.Allow = []string{}
		}
		if it.Value == "" {
			it.Value = known[it.Host]
		}
		if it.Value == "" || len(it.Value) > 8192 || strings.ContainsAny(it.Value, "\r\n\x00") {
			return bad("the credential for %s needs a value in one line", it.Host)
		}
		if slices.ContainsFunc(out, func(other SandboxCredential) bool { return CredentialName(other.Host) == name }) {
			return bad("there are two credentials for %s", name)
		}
		out = append(out, it)
	}
	return out, nil
}

func credentialValues(credentials []SandboxCredential) (string, error) {
	values := map[string]string{}
	for _, it := range credentials {
		values[it.Host] = it.Value
	}
	text, err := encodeEnvironmentJSON(values)
	return string(text), err
}

// openCredentials gives their values to the ones of a sandbox.
func openCredentials(item Sandbox) ([]SandboxCredential, error) {
	values, err := decodeEnvironmentJSON(item.credentialValues)
	if err != nil {
		return nil, fmt.Errorf("credentials of the sandbox %s: %w", item.ID, err)
	}
	out := slices.Clone(item.Credentials)
	for i := range out {
		out[i].Value = values[out[i].Host]
	}
	return out, nil
}

// SetSandboxCredentials changes all of them. One without a value keeps the one that it has. The answer has the
// values, for the node.
func SetSandboxCredentials(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, credentials []SandboxCredential) (item Sandbox, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM sandboxes WHERE id::text = $1 FOR UPDATE`, sandboxID); err != nil {
			return err
		}
		if item, err = oneSandbox(ctx, tx, sandboxID); err != nil {
			return err
		}
		if item.State == SandboxDeleted || item.State == SandboxExpired {
			return SandboxProblemf(SandboxNotRunning, "the sandbox %s ended", item.Name)
		}
		known, err := decodeEnvironmentJSON(item.credentialValues)
		if err != nil {
			return err
		}
		all, err := normalizeCredentials(credentials, known)
		if err != nil {
			return err
		}
		values, err := credentialValues(all)
		if err != nil {
			return err
		}
		item.Credentials = all
		_, err = tx.Exec(ctx, `UPDATE sandboxes SET credentials = $2, credential_values = $3::jsonb, updated_at = NOW() WHERE id::text = $1`, sandboxID, all, values)
		return err
	})
	return item, err
}
