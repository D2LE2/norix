package db_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
)

func TestWorkloadIdentity(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stamp := time.Now().Format("150405.000000") + "@example.com"
	type tenant struct{ org, project, app, node, sandbox string }
	seed := func(name string) (s tenant) {
		s.org, _ = seedTenant(t, ctx, pools.admin, "Identity "+name, "identity-"+name+stamp)
		s.project = one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, s.org)
		environment := one(`INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'Production', 'production') RETURNING id::text`, s.org, s.project)
		s.app = one(`INSERT INTO workloads (organization_id, project_id, environment_id, name, runtime, image_or_source) VALUES ($1::uuid, $2::uuid, $3::uuid, 'web', 'container', 'nginx') RETURNING id::text`, s.org, s.project, environment)
		s.node = one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket) VALUES ($1::uuid, 'n1', decode(md5($2), 'hex'), 'online', TRUE) RETURNING id::text`, s.org, name+stamp)
		one(`INSERT INTO workload_replicas (organization_id, workload_id, replica_index, assigned_node_id) VALUES ($1::uuid, $2::uuid, 0, $3::uuid) RETURNING id::text`, s.org, s.app, s.node)
		s.sandbox = one(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, identity_audience)
			VALUES ($1::uuid, $2::uuid, 'lab', 'blank', 600, 1, 128, 'restricted', NOW() + INTERVAL '10 minutes', $3::uuid, 'vault') RETURNING id::text`, s.org, s.project, s.node)
		return s
	}
	a, b := seed("a"), seed("b")
	actor := db.AuditActor{Email: "identity@example.com"}

	t.Setenv("NORIX_PUBLIC_URL", "http://panel.example.com")
	if _, err := db.SetWorkloadIdentity(ctx, pools.app, a.org, a.app, "sts.amazonaws.com", actor); !errors.Is(err, db.ErrIdentity) {
		t.Fatalf("without https: %v", err)
	}
	t.Setenv("NORIX_PUBLIC_URL", "https://panel.example.com/")
	if _, err := db.SetWorkloadIdentity(ctx, pools.app, a.org, a.app, "two words", actor); !errors.Is(err, db.ErrIdentity) {
		t.Fatalf("a wrong audience: %v", err)
	}
	if _, err := db.SetWorkloadIdentity(ctx, pools.app, b.org, a.app, "sts.amazonaws.com", actor); !errors.Is(err, db.ErrIdentityNotFound) {
		t.Fatalf("the app of another organization: %v", err)
	}
	if tokens, err := db.IdentityTokens(ctx, pools.app, a.org, a.node, []string{a.app}); err != nil || len(tokens) != 0 {
		t.Fatalf("a token that nobody asked for: %v, %v", tokens, err)
	}
	identity, err := db.SetWorkloadIdentity(ctx, pools.app, a.org, a.app, "sts.amazonaws.com", actor)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Issuer != "https://panel.example.com/oidc/"+a.org || identity.Subject != "org/"+a.org+"/project/"+a.project+"/environment/production/app/"+a.app {
		t.Fatalf("%+v", identity)
	}

	keysOf := func(org string) oidc.KeySet {
		t.Helper()
		keys, err := db.IdentityKeys(ctx, pools.system, org)
		if err != nil {
			t.Fatal(err)
		}
		set := &oidc.StaticKeySet{}
		for _, raw := range keys {
			var key jose.JSONWebKey
			if err := json.Unmarshal(raw, &key); err != nil || !key.IsPublic() || strings.Contains(string(raw), `"d"`) {
				t.Fatalf("a key that is not public: %s, %v", raw, err)
			}
			set.PublicKeys = append(set.PublicKeys, key.Key)
		}
		return set
	}
	check := func(org, audience, token string) (*oidc.IDToken, error) {
		return oidc.NewVerifier("https://panel.example.com/oidc/"+org, keysOf(org), &oidc.Config{ClientID: audience}).Verify(ctx, token)
	}
	tokens, err := db.IdentityTokens(ctx, pools.app, a.org, a.node, []string{a.app, a.sandbox, b.app, b.sandbox, "nothing"})
	if err != nil || len(tokens) != 2 {
		t.Fatalf("%d tokens, %v", len(tokens), err)
	}
	slices.SortFunc(tokens, func(x, _ db.IdentityToken) int {
		if x.ID == a.app {
			return -1
		}
		return 1
	})
	token, err := check(a.org, "sts.amazonaws.com", tokens[0].Token)
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := token.Claims(&claims); err != nil || token.Subject != identity.Subject || claims["app_name"] != "web" || claims["project_name"] != "shop" {
		t.Fatalf("%v, %v", claims, err)
	}
	if left := time.Until(token.Expiry); left > 31*time.Minute || left < 25*time.Minute {
		t.Fatalf("it ends in %s", left)
	}
	if token, err := check(a.org, "vault", tokens[1].Token); err != nil || token.Subject != "org/"+a.org+"/project/"+a.project+"/sandbox/"+a.sandbox {
		t.Fatalf("%v, %v", token, err)
	}
	if _, err := check(a.org, "vault", tokens[0].Token); err == nil {
		t.Fatal("it is good for another audience")
	}
	other, err := db.IdentityTokens(ctx, pools.app, b.org, b.node, []string{b.sandbox})
	if err != nil || len(other) != 1 {
		t.Fatalf("%v, %v", other, err)
	}
	if _, err := check(a.org, "vault", other[0].Token); err == nil {
		t.Fatal("a token of another organization is good")
	}
	// A node has nothing of another node, nor of what has ended.
	if tokens, err := db.IdentityTokens(ctx, pools.app, a.org, b.node, []string{a.app, a.sandbox}); err != nil || len(tokens) != 0 {
		t.Fatalf("another node gets %v, %v", tokens, err)
	}
	if _, err := pools.admin.Exec(ctx, `UPDATE sandboxes SET state = 'deleted' WHERE id::text = $1`, a.sandbox); err != nil {
		t.Fatal(err)
	}
	if tokens, err := db.IdentityTokens(ctx, pools.app, a.org, a.node, []string{a.sandbox}); err != nil || len(tokens) != 0 {
		t.Fatalf("a deleted sandbox gets %v, %v", tokens, err)
	}

	// The keys change alone, and a cloud always has the one that it needs.
	age := func(days float64) {
		t.Helper()
		if _, err := pools.admin.Exec(ctx, `UPDATE identity_keys SET created_at = created_at - make_interval(secs => $2) WHERE organization_id = $1::uuid`, a.org, days*86400); err != nil {
			t.Fatal(err)
		}
	}
	keyOf := func() string {
		t.Helper()
		tokens, err := db.IdentityTokens(ctx, pools.app, a.org, a.node, []string{a.app})
		if err != nil || len(tokens) != 1 {
			t.Fatalf("%v, %v", tokens, err)
		}
		if _, err := check(a.org, "sts.amazonaws.com", tokens[0].Token); err != nil {
			t.Fatal(err)
		}
		signed, err := jose.ParseSigned(tokens[0].Token, []jose.SignatureAlgorithm{jose.RS256})
		if err != nil {
			t.Fatal(err)
		}
		return signed.Signatures[0].Header.KeyID
	}
	count := func() string {
		return one(`SELECT count(*)::text FROM identity_keys WHERE organization_id = $1::uuid`, a.org)
	}
	first := keyOf()
	age(91)
	if keyOf() != first || count() != "2" {
		t.Fatal("the new key signs before it was published, or there is none")
	}
	age(1.01)
	second := keyOf()
	if second == first || count() != "2" {
		t.Fatal("the new key does not sign, or the old one is gone too soon")
	}
	age(1)
	if keyOf() != second || count() != "1" {
		t.Fatal("the old key is still published")
	}
	last, _ := db.IdentityTokens(ctx, pools.app, a.org, a.node, []string{a.app})
	if err := db.RotateIdentityKeys(ctx, pools.app, a.org, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := check(a.org, "sts.amazonaws.com", last[0].Token); err == nil || keyOf() == second {
		t.Fatal("a token of before the rotation is good")
	}
	if _, err := check(b.org, "vault", other[0].Token); err != nil {
		t.Fatalf("the rotation touched another organization: %v", err)
	}
	var saved string
	if err := pools.admin.QueryRow(ctx, `SELECT string_agg(encode(private_ciphertext, 'escape'), '') FROM identity_keys`).Scan(&saved); err != nil && !errors.Is(err, pgx.ErrNoRows) || strings.Contains(saved, "MII") {
		t.Fatalf("a private key is in clear text: %v", err)
	}
}
