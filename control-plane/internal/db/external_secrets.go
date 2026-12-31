package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/desiredwatch"
	"github.com/D2LE2/norix/control-plane/internal/externalsecrets"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxSecretStores = 20
	// A deploy asks again. Something that starts later, on another node for example, takes a value this old.
	secretValueAge = 15 * time.Minute
	// A store that does not answer is not asked by every heartbeat.
	secretErrorAge  = 20 * time.Second
	secretFetchTime = 12 * time.Second
	anySecretAge    = 100 * 365 * 24 * time.Hour
	maxSecretValues = 5000

	// The values of everybody are in the memory of one panel, and whoever has the store chooses its size.
	maxSecretSize    = 64 << 10
	maxAppSecrets    = 100
	maxFilledSize    = 1 << 20
	maxTenantValues  = 500
	maxTenantSize    = 8 << 20
	maxTenantReaders = 8
)

// ErrSecretStore says what is wrong with a store. Its text is for the user.
var ErrSecretStore = errors.New("")

var ErrSecretStoreNotFound = errors.New("secret store or project not found")

func secretStoreError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrSecretStore}, args...)...)
}

// SecretStore is a manager of secrets outside of Norix (#483).
type SecretStore struct {
	ID, Name, ProjectID, Kind, Target string
	Config                            externalsecrets.Config
	version                           time.Time
	tenant                            string
}

var secretStoreName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

const secretStoreColumns = `id::text, name, COALESCE(project_id::text, ''), kind, target_hint, config_ciphertext, config_nonce, updated_at, organization_id::text`

func scanSecretStore(row pgx.CollectableRow) (SecretStore, error) {
	var s SecretStore
	var ciphertext, nonce []byte
	if err := row.Scan(&s.ID, &s.Name, &s.ProjectID, &s.Kind, &s.Target, &ciphertext, &nonce, &s.version, &s.tenant); err != nil {
		return s, err
	}
	plain, err := openVariableValue(ciphertext, nonce)
	if err == nil {
		err = json.Unmarshal([]byte(plain), &s.Config)
	}
	if err != nil {
		return s, secretStoreError("the store %q cannot be read: it was saved with another NORIX_BUILD_SECRETS_KEY. Save it again", s.Name)
	}
	return s, nil
}

func listSecretStores(ctx context.Context, tx pgx.Tx, names []string) ([]SecretStore, error) {
	rows, err := tx.Query(ctx, `SELECT `+secretStoreColumns+` FROM secret_stores WHERE $1::text[] IS NULL OR name = ANY($1) ORDER BY name`, names)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSecretStore)
}

func ListSecretStores(ctx context.Context, pool *pgxpool.Pool, tenantID string) (stores []SecretStore, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		stores, err = listSecretStores(ctx, tx, nil)
		return err
	})
	return stores, err
}

// SaveSecretStore creates a store, or changes the one that has this name. A secret credential that is empty
// stays as it was, only while the address and the rest of the credentials are the same.
// With `enter`, nothing is saved until the store lets Norix in.
func SaveSecretStore(ctx context.Context, pool *pgxpool.Pool, tenantID string, in SecretStore, enter bool, actor AuditActor) (SecretStore, error) {
	if !secretStoreName.MatchString(in.Name) {
		return in, secretStoreError("the name has small letters, numbers and hyphens, 40 at most")
	}
	in.Config.Kind = in.Kind
	var kept time.Time // the version of the store whose secret stays
	if in.Config.SecretID == "" && in.Config.SecretAccessKey == "" && in.Config.JWTRole == "" {
		var old []SecretStore
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
			old, err = listSecretStores(ctx, tx, []string{in.Name})
			return err
		}); err != nil {
			return in, err
		}
		if len(old) == 1 {
			config := in.Config
			config.SecretID, config.SecretAccessKey = old[0].Config.SecretID, old[0].Config.SecretAccessKey
			// Never to another address: whoever can change it would receive them.
			if config == old[0].Config {
				in.Config, kept = config, old[0].version
			}
		}
	}
	// It looks for the address in the DNS, which can be slow: without a connection to the database.
	var err error
	if in.Target, err = in.Config.Check(gitssrf.PolicyFromEnv()); err != nil {
		return in, secretStoreError("%v", err)
	}
	if enter {
		// The store receives a token of this organization, also when nothing is saved.
		if in.Config.JWTRole != "" {
			if err := RecordAudit(ctx, pool, tenantID, "secret_store.tried", "secret_store", in.Name, actor, map[string]string{
				"name": in.Name, "target": in.Target, "audience": in.Config.JWTAudience,
			}); err != nil {
				return in, err
			}
		}
		if err := enterSecretStore(ctx, pool, tenantID, in); err != nil {
			return in, err
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// Two people who save at once wait for each other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('secret_stores:' || $1, 0))`, tenantID); err != nil {
			return err
		}
		var known bool // the foreign key does not look at the organization
		var count int
		if err := tx.QueryRow(ctx, `SELECT $1 = '' OR EXISTS (SELECT 1 FROM projects WHERE id::text = $1), (SELECT count(*) FROM secret_stores WHERE name <> $2)`,
			in.ProjectID, in.Name).Scan(&known, &count); err != nil {
			return err
		}
		if !known {
			return ErrSecretStoreNotFound
		}
		if count >= maxSecretStores {
			return secretStoreError("%d stores at most", maxSecretStores)
		}
		if !kept.IsZero() {
			var same bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM secret_stores WHERE name = $1 AND updated_at = $2)`, in.Name, kept).Scan(&same); err != nil {
				return err
			}
			if !same {
				return secretStoreError("somebody changed this store at the same time. Open it again")
			}
		}
		plain, err := json.Marshal(in.Config)
		if err != nil {
			return err
		}
		ciphertext, nonce, err := sealVariableValue(string(plain))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO secret_stores (organization_id, project_id, name, kind, target_hint, config_ciphertext, config_nonce)
			VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7)
			ON CONFLICT (organization_id, name) DO UPDATE SET project_id = excluded.project_id, kind = excluded.kind, target_hint = excluded.target_hint,
				config_ciphertext = excluded.config_ciphertext, config_nonce = excluded.config_nonce, updated_at = clock_timestamp()
			RETURNING id::text`, tenantID, in.ProjectID, in.Name, in.Kind, in.Target, ciphertext, nonce).Scan(&in.ID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "secret_store.saved", "secret_store", in.ID, actor, map[string]string{
			"name": in.Name, "kind": in.Kind, "target": in.Target, "project_id": in.ProjectID,
		})
	})
	return in, err
}

func DeleteSecretStore(ctx context.Context, pool *pgxpool.Pool, tenantID, name string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `DELETE FROM secret_stores WHERE name = $1 RETURNING id::text`, name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSecretStoreNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "secret_store.deleted", "secret_store", id, actor, map[string]string{"name": name})
	})
}

// secretValues keeps what the stores answered, only in the memory of this panel.
type secretValues struct {
	mu        sync.Mutex
	values    map[secretID]*secretValue
	providers map[providerID]externalsecrets.Provider
	readers   map[string]chan struct{} // of each organization, how many can ask at once
}

// The version changes with each save, so nothing that was read with other credentials is used.
type providerID struct {
	tenant  string
	store   string
	version time.Time
}

type secretID struct {
	providerID
	path, key string
}

type secretValue struct {
	text    string
	at      time.Time // zero: there is no value
	problem error
	tried   time.Time
	done    chan struct{} // while somebody is asking
}

var externalValues = &secretValues{
	values:    map[secretID]*secretValue{},
	providers: map[providerID]externalsecrets.Provider{},
	readers:   map[string]chan struct{}{},
}

// get returns a value that is not older than `age`. Without one it starts to ask, once for everybody, and
// returns the channel that closes when there is an answer. `arrived` runs then.
func (s *secretValues) get(pool *pgxpool.Pool, tenantID string, store SecretStore, ref externalsecrets.Ref, age time.Duration, arrived func()) (string, error, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	provider := providerID{store.tenant, store.ID, store.version}
	id := secretID{provider, ref.Path, ref.Key}
	value := s.values[id]
	if value == nil {
		if len(s.values) >= maxSecretValues {
			s.forget()
		}
		s.makeRoom(store.tenant)
		value = &secretValue{}
		s.values[id] = value
	}
	if !value.at.IsZero() && time.Since(value.at) <= age {
		return value.text, nil, nil
	}
	if value.done != nil {
		return "", nil, value.done
	}
	if value.problem != nil && time.Since(value.tried) < min(age, secretErrorAge) {
		return "", value.problem, nil
	}
	reader := s.providers[provider]
	if reader == nil {
		reader = openSecretStore(pool, tenantID, store)
		s.providers[provider] = reader
	}
	readers := s.readersOf(store.tenant)
	done := make(chan struct{})
	value.done = done
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), secretFetchTime)
		defer cancel()
		text, err := "", error(externalsecrets.ErrDown)
		select {
		case readers <- struct{}{}:
			text, err = reader.Get(ctx, ref.Path, ref.Key)
			<-readers
		case <-ctx.Done():
		}
		if len(text) > maxSecretSize {
			text, err = "", externalsecrets.ErrTooLarge
		}
		if err != nil && ctx.Err() != nil {
			err = externalsecrets.ErrDown
		}
		s.mu.Lock()
		value.done, value.tried, value.problem = nil, time.Now(), err
		if err == nil {
			value.text, value.at = strings.Clone(text), time.Now() // not the whole answer behind it
			s.makeRoom(store.tenant)
		} else if !errors.Is(err, externalsecrets.ErrDown) {
			value.text, value.at = "", time.Time{} // somebody took it away: the old one is not good any more
		}
		s.mu.Unlock()
		close(done)
		if arrived != nil {
			arrived()
		}
	}()
	return "", nil, done
}

// readersOf is where whoever asks a store of the organization takes a place. The lock is taken.
func (s *secretValues) readersOf(tenant string) chan struct{} {
	if s.readers[tenant] == nil {
		s.readers[tenant] = make(chan struct{}, maxTenantReaders)
	}
	return s.readers[tenant]
}

// makeRoom forgets the oldest values of one organization when it has too many. The others do not notice.
// The lock is taken.
func (s *secretValues) makeRoom(tenant string) {
	var ids []secretID
	size, count := 0, 0
	for id, value := range s.values {
		if id.tenant == tenant {
			size, count = size+len(value.text), count+1
			if value.done == nil {
				ids = append(ids, id)
			}
		}
	}
	if size <= maxTenantSize && count < maxTenantValues {
		return
	}
	slices.SortFunc(ids, func(a, b secretID) int { return s.values[a].tried.Compare(s.values[b].tried) })
	for _, id := range ids {
		if size <= maxTenantSize/2 && count < maxTenantValues/2 {
			return
		}
		size, count = size-len(s.values[id].text), count-1
		delete(s.values, id)
	}
}

// forget makes room: first the oldest half. The lock is taken.
func (s *secretValues) forget() {
	ids := slices.SortedFunc(maps.Keys(s.values), func(a, b secretID) int { return s.values[a].tried.Compare(s.values[b].tried) })
	for _, id := range ids[:len(ids)/2] {
		if s.values[id].done == nil {
			delete(s.values, id)
		}
	}
	used := map[providerID]bool{}
	for id := range s.values {
		used[id.providerID] = true
	}
	maps.DeleteFunc(s.providers, func(id providerID, _ externalsecrets.Provider) bool { return !used[id] })
}

// externalRefs lists the references of some variables, with the name of the first variable that has each one.
func externalRefs(env map[string]string) (map[externalsecrets.Ref]string, error) {
	var refs map[externalsecrets.Ref]string
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if externalsecrets.Malformed(env[name]) {
			return nil, &VariablesError{Key: name, Reason: "has a reference that is not complete: it is like ${secret:STORE:PATH#KEY}"}
		}
		for _, ref := range externalsecrets.Refs(env[name]) {
			if refs == nil {
				refs = map[externalsecrets.Ref]string{}
			}
			if _, seen := refs[ref]; !seen {
				refs[ref] = name
			}
		}
	}
	return refs, nil
}

// errSecretsOnTheirWay: ask again when they arrive. It is not a problem of the app.
var errSecretsOnTheirWay = errors.New("the secrets of the app are on their way")

// fillExternalSecrets puts the values in the place of the references. It never waits: when a value is
// missing it starts to ask, and says errSecretsOnTheirWay or what is wrong. Without references it costs nothing.
func fillExternalSecrets(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx, tenantID, projectID string, env map[string]string, age time.Duration, arrived func()) (map[string]string, []<-chan struct{}, error) {
	refs, err := externalRefs(env)
	if err != nil || len(refs) == 0 {
		return env, nil, err
	}
	if len(refs) > maxAppSecrets {
		return nil, nil, &VariablesError{Key: firstName(refs), Reason: fmt.Sprintf("and the others have more than %d different secrets", maxAppSecrets)}
	}
	var names []string
	for ref := range refs {
		names = append(names, ref.Store)
	}
	stores, err := listSecretStores(ctx, tx, names)
	if err != nil && !errors.Is(err, ErrSecretStore) {
		return nil, nil, err
	}
	if err != nil {
		return nil, nil, &VariablesError{Key: firstName(refs), Reason: "comes from a store that cannot be read. Save the store again"}
	}
	values := map[externalsecrets.Ref]string{}
	var waits []<-chan struct{}
	var problem error
	for ref, name := range refs {
		i := slices.IndexFunc(stores, func(s SecretStore) bool {
			return s.Name == ref.Store && (s.ProjectID == "" || s.ProjectID == projectID)
		})
		if i < 0 {
			return nil, nil, &VariablesError{Key: name, Reason: fmt.Sprintf("comes from the store %q, and this project has none with that name", ref.Store)}
		}
		value, err, wait := externalValues.get(pool, tenantID, stores[i], ref, age, arrived)
		switch {
		case wait != nil:
			waits = append(waits, wait)
		case err != nil:
			problem = &VariablesError{Key: name, Reason: fmt.Sprintf("cannot be read from the store %q: %v", ref.Store, err)}
		}
		values[ref] = value
	}
	if len(waits) > 0 {
		return nil, waits, errSecretsOnTheirWay
	}
	if problem != nil {
		return nil, nil, problem
	}
	// A variable can repeat a reference: count before building the text.
	for name, text := range env {
		size := len(text)
		for _, ref := range externalsecrets.Refs(text) {
			size += len(values[ref])
		}
		if size > maxFilledSize && len(externalsecrets.Refs(text)) > 0 {
			return nil, nil, &VariablesError{Key: name, Reason: "is larger than 1 MB with its secrets"}
		}
	}
	filled := make(map[string]string, len(env))
	for name, text := range env {
		filled[name] = externalsecrets.Fill(text, func(ref externalsecrets.Ref) string { return values[ref] })
	}
	return filled, nil, nil
}

func firstName(refs map[externalsecrets.Ref]string) string {
	return slices.Min(slices.Collect(maps.Values(refs)))
}

// ReadExternalSecrets asks the stores now, and waits for them. With an error nothing may start.
func ReadExternalSecrets(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string, env map[string]string) (filled map[string]string, err error) {
	if refs, err := externalRefs(env); err != nil || len(refs) == 0 {
		return env, err
	}
	ctx, cancel := context.WithTimeout(ctx, secretFetchTime+time.Second)
	defer cancel()
	start := time.Now()
	for {
		var waits []<-chan struct{}
		// The connection does not wait with us.
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
			filled, waits, err = fillExternalSecrets(ctx, pool, tx, tenantID, projectID, env, time.Since(start), nil)
			if errors.Is(err, errSecretsOnTheirWay) {
				err = nil
			}
			return err
		}); err != nil || len(waits) == 0 {
			return filled, err
		}
		for _, wait := range waits {
			select {
			case <-wait:
			case <-ctx.Done():
				return nil, &VariablesError{Key: "secret", Reason: "cannot be read: " + externalsecrets.ErrDown.Error()}
			}
		}
	}
}

// tellNode is what happens when the values arrive: the node asks for its plan again.
func tellNode(nodeID string) func() {
	return func() { desiredwatch.Default.Notify(nodeID) }
}

func openSecretStore(pool *pgxpool.Pool, tenantID string, store SecretStore) externalsecrets.Provider {
	return externalsecrets.New(store.Config, gitssrf.PolicyFromEnv(), func(ctx context.Context, audience string) (string, error) {
		return storeToken(ctx, pool, tenantID, store.Name, audience)
	})
}

// enterSecretStore says why a store does not let Norix in.
func enterSecretStore(ctx context.Context, pool *pgxpool.Pool, tenantID string, store SecretStore) error {
	ctx, cancel := context.WithTimeout(ctx, secretFetchTime)
	defer cancel()
	externalValues.mu.Lock()
	readers := externalValues.readersOf(tenantID)
	externalValues.mu.Unlock()
	select {
	case readers <- struct{}{}:
		defer func() { <-readers }()
	case <-ctx.Done():
		return secretStoreError("%v", externalsecrets.ErrDown)
	}
	err := openSecretStore(pool, tenantID, store).Enter(ctx)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return secretStoreError("%v", externalsecrets.ErrDown)
	case errors.Is(err, externalsecrets.ErrDenied):
		return secretStoreError("the store does not accept the credentials (SECRET_DENIED)")
	}
	return secretStoreError("%v", err)
}

// CheckSecretStore reads one secret, to see if the store works. It does not say the value. Without a path it only
// enters the store.
func CheckSecretStore(ctx context.Context, pool *pgxpool.Pool, tenantID, name, path, key string) error {
	if path == "" {
		var stores []SecretStore
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
			stores, err = listSecretStores(ctx, tx, []string{name})
			return err
		}); err != nil {
			return err
		}
		if len(stores) == 0 {
			return ErrSecretStoreNotFound
		}
		return enterSecretStore(ctx, pool, tenantID, stores[0])
	}
	reference, ok := externalsecrets.ExactRef(name, path, key)
	if !ok {
		return secretStoreError("the path or the key has a character that a reference cannot have")
	}
	var projectID string
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT COALESCE(project_id::text, '') FROM secret_stores WHERE name = $1`, name).Scan(&projectID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSecretStoreNotFound
		}
		return err
	}); err != nil {
		return err
	}
	_, err := ReadExternalSecrets(ctx, pool, tenantID, projectID, map[string]string{"check": reference})
	var problem *VariablesError
	if errors.As(err, &problem) {
		return secretStoreError("it %s", problem.Reason)
	}
	return err
}

// SecretStoreApp is an app with the secrets that it takes from a store, as PATH#KEY.
type SecretStoreApp struct {
	ID, Name, ProjectID, Status string
	ContainerPort               int32
	Secrets                     []string
}

// AppsOfSecretStores lists, for each store, the apps whose own or shared variables come from it.
func AppsOfSecretStores(ctx context.Context, pool *pgxpool.Pool, tenantID string) (map[string][]SecretStoreApp, error) {
	var ids []string
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text FROM workloads WHERE status NOT IN ('deleting') ORDER BY name`)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		return nil, err
	}
	stores := map[string][]SecretStoreApp{}
	for _, id := range ids {
		app, err := GetWorkload(ctx, pool, tenantID, id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // deleted a moment ago
		}
		if err != nil {
			return nil, err
		}
		secrets := map[string][]string{}
		for _, name := range slices.Sorted(maps.Keys(app.Environment)) {
			for _, ref := range externalsecrets.Refs(app.Environment[name]) {
				text := ref.Path
				if ref.Key != "" {
					text += "#" + ref.Key
				}
				if !slices.Contains(secrets[ref.Store], text) {
					secrets[ref.Store] = append(secrets[ref.Store], text)
				}
			}
		}
		for store, list := range secrets {
			stores[store] = append(stores[store], SecretStoreApp{app.ID, app.Name, app.ProjectID, app.Status, app.ContainerPort, list})
		}
	}
	return stores, nil
}

// SandboxExternalSecrets fills the references of the secrets of a sandbox. A normal variable is saved in
// clear text, so it cannot have them.
func SandboxExternalSecrets(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string, env, secrets map[string]string) (map[string]string, error) {
	if refs, err := externalRefs(env); err != nil || len(refs) > 0 {
		return nil, SandboxProblemf(SandboxInvalid, "a reference to a secret goes in secrets, not in env")
	}
	filled, err := ReadExternalSecrets(ctx, pool, tenantID, projectID, secrets)
	var problem *VariablesError
	if errors.As(err, &problem) {
		return nil, SandboxProblemf(SandboxInvalid, "%v", problem)
	}
	return filled, err
}
