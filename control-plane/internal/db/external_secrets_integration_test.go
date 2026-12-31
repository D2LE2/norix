package db_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/externalsecrets"
)

// fakeVault answers any login, and gives the value that it has now to any key PASSWORD.
type fakeVault struct {
	during atomic.Pointer[func()] // runs once, in the next login
	value  atomic.Value
	down   atomic.Bool
	reads  atomic.Int64
}

func (f *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	switch {
	case f.down.Load():
		http.Error(w, "", http.StatusBadGateway)
	case strings.HasSuffix(r.URL.Path, "/login"):
		if during := f.during.Swap(nil); during != nil {
			(*during)()
		}
		_, _ = w.Write([]byte(`{"auth":{"client_token":"t","lease_duration":3600}}`))
	default:
		f.reads.Add(1)
		_, _ = w.Write([]byte(`{"data":{"data":{"PASSWORD":"` + f.value.Load().(string) + `"}}}`))
	}
}

func TestExternalSecrets(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	vault := &fakeVault{}
	vault.value.Store("first-value")
	server := httptest.NewServer(vault)
	defer server.Close()
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stamp := time.Now().Format("150405.000000") + "@example.com"
	org, _ := seedTenant(t, ctx, pools.admin, "Secrets A", "secrets-a"+stamp)
	other, _ := seedTenant(t, ctx, pools.admin, "Secrets B", "secrets-b"+stamp)
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	environment := one(`INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'Production', 'production') RETURNING id::text`, org, project)
	node := one(`INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, 'n1', decode(md5($2), 'hex'), 'online', NOW(), TRUE, 8000, 8000, 4) RETURNING id::text`, org, stamp)
	actor := db.AuditActor{Email: "secrets@example.com"}
	create := func(name string, env map[string]string) string {
		t.Helper()
		app, err := db.CreateWorkload(ctx, pools.app, org, db.Workload{
			ProjectID: project, EnvironmentID: environment, Name: name, Runtime: "container", ImageOrSource: "nginx:alpine",
			Environment: env, MemoryLimitMB: 64, CPUShares: 128, ContainerPort: 80, ReplicaCount: 1,
		}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return app.ID
	}
	plain := create("plain", map[string]string{"A": "1"})
	web := create("web", map[string]string{"URL": "postgres://app:${secret:vault:kv/app#PASSWORD}@db", "A": "1"})
	deploy := func(id string) error {
		_, _, err := db.DeployWorkload(ctx, pools.app, org, id, node, 0, 80, actor)
		return err
	}
	wanted := func(id string) *db.DesiredWorkload {
		t.Helper()
		items, err := db.ListDesiredWorkloadsForNode(ctx, pools.app, org, node)
		if err != nil {
			t.Fatal(err)
		}
		for i := range items {
			if items[i].WorkloadID == id {
				return &items[i]
			}
		}
		return nil
	}

	// Without the store: nothing starts, and the error says which variable.
	var problem *db.VariablesError
	if err := deploy(web); !errors.As(err, &problem) || problem.Key != "URL" || strings.Contains(err.Error(), "kv/app") {
		t.Fatalf("without a store: %v", err)
	}
	store := db.SecretStore{Name: "vault", Kind: "vault", Config: externalsecrets.Config{Address: server.URL, RoleID: "r", SecretID: "store-s3cret"}}
	if _, err := db.SaveSecretStore(ctx, pools.app, org, store, false, actor); err != nil {
		t.Fatal(err)
	}
	if err := deploy(web); err != nil {
		t.Fatal(err)
	}
	item := wanted(web)
	if item == nil || item.Environment["URL"] != "postgres://app:first-value@db" || item.Environment["A"] != "1" {
		t.Fatalf("the node gets %+v", item)
	}

	// Nothing of it is in the database.
	var saved string
	if err := pools.admin.QueryRow(ctx, `SELECT (SELECT string_agg(row_to_json(s)::text || encode(config_ciphertext, 'escape'), '') FROM secret_stores s) ||
		(SELECT string_agg(row_to_json(a)::text, '') FROM audit_events a WHERE organization_id = $1::uuid) ||
		(SELECT string_agg(row_to_json(w)::text, '') FROM workloads w WHERE organization_id = $1::uuid)`, org).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"first-value", "store-s3cret"} {
		if strings.Contains(saved, hidden) {
			t.Errorf("%s is in the database", hidden)
		}
	}
	app, err := db.GetWorkload(ctx, pools.app, org, web)
	if err != nil || strings.Contains(app.Environment["URL"], "first-value") {
		t.Fatalf("the panel shows the value: %v, %v", app.Environment, err)
	}

	// Another value: the next deploy has it, and not a moment before.
	reads := vault.reads.Load()
	vault.value.Store("second-value")
	if got := wanted(web).Environment["URL"]; got != "postgres://app:first-value@db" || vault.reads.Load() != reads {
		t.Fatalf("%q after %d reads", got, vault.reads.Load()-reads)
	}
	if err := deploy(web); err != nil {
		t.Fatal(err)
	}
	if got := wanted(web).Environment["URL"]; got != "postgres://app:second-value@db" {
		t.Fatalf("after the deploy: %q", got)
	}

	// The store is down: this app cannot be deployed, and the others do not notice.
	vault.down.Store(true)
	if err := deploy(web); !errors.As(err, &problem) || !strings.Contains(err.Error(), "SECRET_STORE_DOWN") {
		t.Fatalf("with the store down: %v", err)
	}
	if message := one(`SELECT last_error FROM workloads WHERE id::text = $1`, web); !strings.Contains(message, "SECRET_STORE_DOWN") {
		t.Fatalf("the page of the app says %q", message)
	}
	start := time.Now()
	if err := deploy(plain); err != nil || wanted(plain) == nil {
		t.Fatalf("an app without secrets: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("an app without secrets waited %s", time.Since(start))
	}
	vault.down.Store(false)

	// A store of a project is not for the others, and an organization does not see the ones of another.
	if stores, err := db.ListSecretStores(ctx, pools.app, other); err != nil || len(stores) != 0 {
		t.Fatalf("the other organization sees %v, %v", stores, err)
	}
	if _, err := db.ReadExternalSecrets(ctx, pools.app, other, project, map[string]string{"X": "${secret:vault:kv/app#PASSWORD}"}); !errors.As(err, &problem) {
		t.Fatalf("the other organization reads: %v", err)
	}
	if err := db.DeleteSecretStore(ctx, pools.app, other, "vault", actor); !errors.Is(err, db.ErrSecretStoreNotFound) {
		t.Fatalf("the other organization deletes: %v", err)
	}
	foreign := store
	foreign.ProjectID = project
	if _, err := db.SaveSecretStore(ctx, pools.app, other, foreign, false, actor); !errors.Is(err, db.ErrSecretStoreNotFound) {
		t.Fatalf("a store for a project of another organization: %v", err)
	}
	second := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'second') RETURNING id::text`, org)
	narrow := store
	narrow.ProjectID = second
	if _, err := db.SaveSecretStore(ctx, pools.app, org, narrow, false, actor); err != nil {
		t.Fatal(err)
	}
	if err := deploy(web); !errors.As(err, &problem) {
		t.Fatalf("a store of another project: %v", err)
	}

	// The secret of the credentials is not sent to a new address.
	moved := store
	moved.Config.SecretID, moved.Config.Address = "", "http://127.0.0.1:1"
	if _, err := db.SaveSecretStore(ctx, pools.app, org, moved, false, actor); !errors.Is(err, db.ErrSecretStore) {
		t.Fatalf("another address with the credentials of before: %v", err)
	}
	moved.Config.Address = server.URL
	if _, err := db.SaveSecretStore(ctx, pools.app, org, moved, false, actor); err != nil {
		t.Fatalf("the same address: %v", err)
	}
	if err := deploy(web); err != nil {
		t.Fatal(err)
	}

	apps, err := db.AppsOfSecretStores(ctx, pools.app, org)
	if err != nil || len(apps) != 1 || len(apps["vault"]) != 1 || apps["vault"][0].ID != web || !slices.Equal(apps["vault"][0].Secrets, []string{"kv/app#PASSWORD"}) {
		t.Fatalf("apps = %v, %v", apps, err)
	}

	// With the check, a store that does not answer is not saved.
	vault.down.Store(true)
	fresh := store
	fresh.Name = "fresh"
	if _, err := db.SaveSecretStore(ctx, pools.app, org, fresh, true, actor); !errors.Is(err, db.ErrSecretStore) || !strings.Contains(err.Error(), "SECRET_STORE_DOWN") {
		t.Fatalf("a store that is down: %v", err)
	}
	if err := db.CheckSecretStore(ctx, pools.app, org, "vault", "", ""); !errors.Is(err, db.ErrSecretStore) {
		t.Fatalf("enter a store that is down: %v", err)
	}
	vault.down.Store(false)
	if stores, err := db.ListSecretStores(ctx, pools.app, org); err != nil || len(stores) != 1 {
		t.Fatalf("it was saved: %v, %v", stores, err)
	}
	if _, err := db.SaveSecretStore(ctx, pools.app, org, fresh, true, actor); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckSecretStore(ctx, pools.app, org, "vault", "", ""); err != nil {
		t.Fatal(err)
	}
	// Somebody changes the secret while the store answers to another person, who kept the old one.
	changed := fresh
	changed.Config.SecretID = "new"
	change := func() {
		if _, err := db.SaveSecretStore(ctx, pools.app, org, changed, false, actor); err != nil {
			t.Error(err)
		}
	}
	vault.during.Store(&change)
	kept := fresh
	kept.Config.SecretID = ""
	if _, err := db.SaveSecretStore(ctx, pools.app, org, kept, true, actor); !errors.Is(err, db.ErrSecretStore) || !strings.Contains(err.Error(), "at the same time") {
		t.Fatalf("the old secret came back: %v", err)
	}
	// A token of the organization went out, so the log says it, also when nothing is saved.
	t.Setenv("NORIX_PUBLIC_URL", "https://panel.example.com")
	tried := db.SecretStore{Name: "tried", Kind: "vault", Config: externalsecrets.Config{Address: server.URL, JWTRole: "norix", JWTAudience: "vault"}}
	vault.down.Store(true)
	if _, err := db.SaveSecretStore(ctx, pools.app, org, tried, true, actor); !errors.Is(err, db.ErrSecretStore) {
		t.Fatal(err)
	}
	vault.down.Store(false)
	one(`SELECT id::text FROM audit_events WHERE organization_id = $1::uuid AND action = 'secret_store.tried' AND resource_id = 'tried'`, org)
	if err := db.CheckSecretStore(ctx, pools.app, other, "vault", "", ""); !errors.Is(err, db.ErrSecretStoreNotFound) {
		t.Fatalf("the other organization enters: %v", err)
	}

	// The panel sees a variable that is only a reference, and nothing of the ones with more text.
	exact := create("exact", map[string]string{"ONE": "${secret:vault:kv/app#PASSWORD}", "MORE": "x ${secret:vault:kv/app#PASSWORD}", "PLAIN": "hidden"})
	all, err := db.ListWorkloads(ctx, pools.app, org, project, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range all {
		if app.ID != exact {
			continue
		}
		if seen := db.MaskWorkloadEnvironment(app); seen["ONE"] != "${secret:vault:kv/app#PASSWORD}" || seen["MORE"] != db.EnvVarMaskedPlaceholder || seen["PLAIN"] != db.EnvVarMaskedPlaceholder {
			t.Fatalf("the panel sees %v", seen)
		}
		app.OwnEnvironment = map[string]string{} // as if it came from a shared variable
		if seen := db.MaskWorkloadEnvironment(app); seen["ONE"] != db.EnvVarMaskedPlaceholder {
			t.Fatalf("saving the app would copy a shared variable: %v", seen)
		}
	}
	if err := db.CheckSecretStore(ctx, pools.app, org, "vault", "kv/app", "NONE"); !errors.Is(err, db.ErrSecretStore) || !strings.Contains(err.Error(), "SECRET_NOT_FOUND") {
		t.Fatalf("check = %v", err)
	}
	if err := db.CheckSecretStore(ctx, pools.app, org, "vault", "kv/app", "PASSWORD"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SandboxExternalSecrets(ctx, pools.app, org, project, map[string]string{"X": "${secret:vault:kv/app#PASSWORD}"}, nil); err == nil {
		t.Fatal("a normal variable of a sandbox took a secret")
	}
	if got, err := db.SandboxExternalSecrets(ctx, pools.app, org, project, nil, map[string]string{"X": "${secret:vault:kv/app#PASSWORD}"}); err != nil || got["X"] != "second-value" {
		t.Fatalf("%v, %v", got, err)
	}
}

// Whoever has the store chooses what it answers, and the memory of the panel is of everybody.
func TestExternalSecretsHaveLimits(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	vault := &fakeVault{}
	server := httptest.NewServer(vault)
	defer server.Close()
	stamp := time.Now().Format("150405.000000") + "@example.com"
	org, _ := seedTenant(t, ctx, pools.admin, "Secrets L", "secrets-l"+stamp)
	actor := db.AuditActor{Email: "secrets@example.com"}
	save := func() {
		t.Helper()
		store := db.SecretStore{Name: "vault", Kind: "vault", Config: externalsecrets.Config{Address: server.URL, RoleID: "r", SecretID: "s"}}
		if _, err := db.SaveSecretStore(ctx, pools.app, org, store, false, actor); err != nil {
			t.Fatal(err)
		}
	}
	read := func(text string) error {
		_, err := db.ReadExternalSecrets(ctx, pools.app, org, "", map[string]string{"A": text})
		return err
	}
	const ref = "${secret:vault:kv/app#PASSWORD}"
	vault.value.Store(strings.Repeat("x", 65<<10))
	save()
	if err := read(ref); err == nil || !strings.Contains(err.Error(), "SECRET_TOO_LARGE") {
		t.Fatalf("a value of 65 KB: %v", err)
	}
	vault.value.Store(strings.Repeat("x", 60<<10))
	save()
	if err := read(strings.Repeat(ref, 3)); err != nil {
		t.Fatal(err)
	}
	if err := read(strings.Repeat(ref, 1000)); err == nil || !strings.Contains(err.Error(), "larger than 1 MB") {
		t.Fatalf("60 MB in a variable: %v", err)
	}
	many := ""
	for i := range 101 {
		many += fmt.Sprintf("${secret:vault:kv/app%d#PASSWORD}", i)
	}
	if err := read(many); err == nil || !strings.Contains(err.Error(), "more than 100") {
		t.Fatalf("101 secrets: %v", err)
	}
	if err := db.CheckSecretStore(ctx, pools.app, org, "vault", "kv/1#k}"+ref+"${secret:vault:kv/2", "k"); err == nil || !strings.Contains(err.Error(), "character") {
		t.Fatalf("two references as one: %v", err)
	}
}
