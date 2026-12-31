package db

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// A token cannot be taken back, so it is short. The node asks for another one long before it ends.
	identityTokenTime = 30 * time.Minute
	identityKeyTime   = 90 * 24 * time.Hour
	// Clouds remember the public keys for a while: a new one is published this long before it signs.
	identityKeyAhead = 24 * time.Hour
	identityKeyBits  = 2048
	maxIdentityIDs   = 1000
	// IdentityFile is where a container has its token.
	IdentityFile = "/var/run/norix/identity/token"
)

// ErrIdentity says what is wrong. Its text is for the user.
var ErrIdentity = errors.New("")

var ErrIdentityNotFound = errors.New("app not found")

func identityError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrIdentity}, args...)...)
}

// IdentityIssuer is the address that a cloud trusts. Each organization has its own.
func IdentityIssuer(tenantID string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("NORIX_PUBLIC_URL")), "/")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || parsed.Scheme != "https" {
		return "", identityError("the panel needs a public address with https: set NORIX_PUBLIC_URL. The cloud reads there the keys of the tokens")
	}
	return base + "/oidc/" + tenantID, nil
}

// WorkloadIdentity is who an app is, for others. Without an audience it has no token.
type WorkloadIdentity struct{ Issuer, Subject, Audience string }

func validAudience(audience string) error {
	if len(audience) > 500 || strings.ContainsFunc(audience, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return identityError("the audience is a text without spaces, such as sts.amazonaws.com")
	}
	return nil
}

func appSubject(tenantID, projectID, environment, workloadID string) string {
	return "org/" + tenantID + "/project/" + projectID + "/environment/" + environment + "/app/" + workloadID
}

func sandboxSubject(tenantID, projectID, sandboxID string) string {
	return "org/" + tenantID + "/project/" + projectID + "/sandbox/" + sandboxID
}

// SandboxSubject is empty when the sandbox has no token.
func SandboxSubject(s Sandbox) string {
	if s.IdentityAudience == "" {
		return ""
	}
	return sandboxSubject(s.OrganizationID, s.ProjectID, s.ID)
}

// CheckSandboxIdentity says why a sandbox cannot have the token that it asks for.
func CheckSandboxIdentity(tenantID string, s Sandbox) error {
	if s.IdentityAudience == "" {
		return nil
	}
	err := validAudience(s.IdentityAudience)
	if err == nil {
		_, err = IdentityIssuer(tenantID)
	}
	if err != nil {
		return SandboxProblemf(SandboxInvalid, "%v", err)
	}
	return nil
}

func GetWorkloadIdentity(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) (out WorkloadIdentity, err error) {
	if out.Issuer, err = IdentityIssuer(tenantID); err != nil {
		return out, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var project, environment string
		err := tx.QueryRow(ctx, `SELECT w.project_id::text, e.slug, w.identity_audience FROM workloads w JOIN environments e ON e.id = w.environment_id WHERE w.id::text = $1`,
			workloadID).Scan(&project, &environment, &out.Audience)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrIdentityNotFound
		}
		out.Subject = appSubject(tenantID, project, environment, workloadID)
		return err
	})
	return out, err
}

// SetWorkloadIdentity gives an app a token in its next deploy, or takes it away.
func SetWorkloadIdentity(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, audience string, actor AuditActor) (WorkloadIdentity, error) {
	if err := validAudience(audience); err != nil {
		return WorkloadIdentity{}, err
	}
	out, err := GetWorkloadIdentity(ctx, pool, tenantID, workloadID)
	if err != nil {
		return out, err
	}
	out.Audience = audience
	return out, withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE workloads SET identity_audience = $2, updated_at = NOW() WHERE id = $1::uuid`, workloadID, audience); err != nil {
			return err
		}
		if audience != "" {
			// So the keys are published before the cloud asks for them.
			if _, err := identitySigner(ctx, tx, tenantID, time.Now()); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, tenantID, "workload.identity_changed", "workload", workloadID, actor, map[string]string{"audience": audience})
	})
}

type identityKey struct {
	id        string
	private   []byte
	public    json.RawMessage
	createdAt time.Time
}

func listIdentityKeys(ctx context.Context, tx pgx.Tx) ([]identityKey, error) {
	rows, err := tx.Query(ctx, `SELECT id, private_ciphertext, private_nonce, public_key, created_at FROM identity_keys ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (k identityKey, err error) {
		var ciphertext, nonce []byte
		if err := row.Scan(&k.id, &ciphertext, &nonce, &k.public, &k.createdAt); err != nil {
			return k, err
		}
		// One that cannot be read is still published: its last tokens can be good.
		if plain, err := openVariableValue(ciphertext, nonce); err == nil {
			k.private, _ = base64.StdEncoding.DecodeString(plain)
		}
		return k, nil
	})
}

func newIdentityKey(ctx context.Context, tx pgx.Tx, tenantID string, now time.Time) (k identityKey, err error) {
	private, err := rsa.GenerateKey(rand.Reader, identityKeyBits)
	if err != nil {
		return k, err
	}
	k = identityKey{id: rand.Text(), private: x509.MarshalPKCS1PrivateKey(private), createdAt: now}
	if k.public, err = json.Marshal(jose.JSONWebKey{Key: private.Public(), KeyID: k.id, Algorithm: string(jose.RS256), Use: "sig"}); err != nil {
		return k, err
	}
	ciphertext, nonce, err := sealVariableValue(base64.StdEncoding.EncodeToString(k.private))
	if err != nil {
		return k, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO identity_keys (id, organization_id, private_ciphertext, private_nonce, public_key, created_at) VALUES ($1, $2::uuid, $3, $4, $5, $6)`,
		k.id, tenantID, ciphertext, nonce, k.public, now)
	return k, err
}

// identitySigner returns the key that signs now. It makes the next one in time, and deletes the ones whose
// tokens have all ended.
func identitySigner(ctx context.Context, tx pgx.Tx, tenantID string, now time.Time) (jose.Signer, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('identity_keys:' || $1, 0))`, tenantID); err != nil {
		return nil, err
	}
	keys, err := listIdentityKeys(ctx, tx)
	if err != nil {
		return nil, err
	}
	readable := slices.DeleteFunc(slices.Clone(keys), func(k identityKey) bool { return k.private == nil })
	if len(readable) == 0 || now.Sub(readable[len(readable)-1].createdAt) > identityKeyTime {
		key, err := newIdentityKey(ctx, tx, tenantID, now)
		if err != nil {
			return nil, err
		}
		keys, readable = append(keys, key), append(readable, key)
	}
	current := readable[0]
	for _, key := range readable {
		if now.Sub(key.createdAt) >= identityKeyAhead {
			current = key
		}
	}
	for _, key := range keys {
		if key.createdAt.Before(current.createdAt) && now.Sub(current.createdAt) > identityKeyAhead+2*identityTokenTime {
			if _, err := tx.Exec(ctx, `DELETE FROM identity_keys WHERE id = $1`, key.id); err != nil {
				return nil, err
			}
		}
	}
	private, err := x509.ParsePKCS1PrivateKey(current.private)
	if err != nil {
		return nil, err
	}
	return jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: private, KeyID: current.id}}, (&jose.SignerOptions{}).WithType("JWT"))
}

// IdentityKeys is what a cloud reads to check the tokens of an organization. Anybody can read it.
func IdentityKeys(ctx context.Context, systemPool *pgxpool.Pool, tenantID string) (keys []json.RawMessage, err error) {
	err = withTenantTx(ctx, systemPool, tenantID, func(tx pgx.Tx) error {
		saved, err := listIdentityKeys(ctx, tx)
		for _, key := range saved {
			keys = append(keys, key.public)
		}
		return err
	})
	return keys, err
}

// RotateIdentityKeys deletes all the keys, for when somebody took one. The tokens of before stop being good as
// soon as each cloud reads the new ones.
func RotateIdentityKeys(ctx context.Context, pool *pgxpool.Pool, tenantID string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM identity_keys`); err != nil {
			return err
		}
		if _, err := identitySigner(ctx, tx, tenantID, time.Now()); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "identity_keys.rotated", "organization", tenantID, actor, nil)
	})
}

// IdentityToken is for one app or sandbox.
type IdentityToken struct {
	ID, Token string
	ExpiresAt time.Time
}

type identityClaims struct {
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id,omitempty"`
	ProjectName    string `json:"project_name,omitempty"`
	Environment    string `json:"environment,omitempty"`
	AppID          string `json:"app_id,omitempty"`
	AppName        string `json:"app_name,omitempty"`
	SandboxID      string `json:"sandbox_id,omitempty"`
	SandboxName    string `json:"sandbox_name,omitempty"`
}

// IdentityTokens signs the tokens of what a node runs. The ids of something else have no answer.
func IdentityTokens(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, ids []string) (tokens []IdentityToken, err error) {
	if len(ids) == 0 || len(ids) > maxIdentityIDs {
		return nil, nil
	}
	issuer, err := IdentityIssuer(tenantID)
	if err != nil {
		return nil, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT w.id::text, w.name, TRUE, w.identity_audience, w.project_id::text, p.name, e.slug
			FROM workloads w JOIN projects p ON p.id = w.project_id JOIN environments e ON e.id = w.environment_id
			WHERE w.id::text = ANY($2) AND w.identity_audience <> '' AND w.status <> 'deleting'
			  AND EXISTS (SELECT 1 FROM workload_replicas r WHERE r.workload_id = w.id AND r.assigned_node_id = $1::uuid)
			UNION ALL
			SELECT s.id::text, s.name, FALSE, s.identity_audience, s.project_id::text, p.name, ''
			FROM sandboxes s JOIN projects p ON p.id = s.project_id
			WHERE s.id::text = ANY($2) AND s.identity_audience <> '' AND s.node_id = $1::uuid AND s.state NOT IN ('expired', 'deleted') AND s.expires_at > NOW()`, nodeID, ids)
		if err != nil {
			return err
		}
		type subject struct {
			ID, Name                                      string
			App                                           bool
			Audience, ProjectID, ProjectName, Environment string
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[subject])
		if err != nil || len(found) == 0 {
			return err
		}
		now := time.Now()
		signer, err := identitySigner(ctx, tx, tenantID, now)
		if err != nil {
			return err
		}
		for _, s := range found {
			more := identityClaims{OrganizationID: tenantID, ProjectID: s.ProjectID, ProjectName: s.ProjectName, Environment: s.Environment}
			sub := sandboxSubject(tenantID, s.ProjectID, s.ID)
			if s.App {
				sub = appSubject(tenantID, s.ProjectID, s.Environment, s.ID)
				more.AppID, more.AppName = s.ID, s.Name
			} else {
				more.SandboxID, more.SandboxName = s.ID, s.Name
			}
			token, err := signIdentity(signer, issuer, sub, s.Audience, now, more)
			if err != nil {
				return err
			}
			tokens = append(tokens, IdentityToken{ID: s.ID, Token: token, ExpiresAt: now.Add(identityTokenTime)})
		}
		return nil
	})
	return tokens, err
}

func signIdentity(signer jose.Signer, issuer, subject, audience string, now time.Time, more any) (string, error) {
	return jwt.Signed(signer).Claims(jwt.Claims{
		Issuer: issuer, Subject: subject, Audience: jwt.Audience{audience}, ID: rand.Text(),
		// A cloud whose clock is a bit behind accepts it too.
		IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)), Expiry: jwt.NewNumericDate(now.Add(identityTokenTime)),
	}).Claims(more).Serialize()
}

// storeToken is who Norix is for a store of secrets: org/ID/secret-store/NAME.
func storeToken(ctx context.Context, pool *pgxpool.Pool, tenantID, name, audience string) (token string, err error) {
	issuer, err := IdentityIssuer(tenantID)
	if err != nil {
		return "", err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		now := time.Now()
		signer, err := identitySigner(ctx, tx, tenantID, now)
		if err != nil {
			return err
		}
		token, err = signIdentity(signer, issuer, "org/"+tenantID+"/secret-store/"+name, audience, now, identityClaims{OrganizationID: tenantID})
		return err
	})
	if err != nil {
		slog.Error("sign the token of a secret store", "error", err)
		return "", errors.New("Norix could not sign its token: see the log of the panel")
	}
	return token, nil
}
