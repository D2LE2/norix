package auditstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What a program of a user reads. A change here is another version of the schema.
func TestSchema(t *testing.T) {
	event := eventOf("o1", db.AuditExportEvent{ID: 7, ActorUserID: "u1", ActorEmail: "ana@example.com", Action: "app.deployed", ResourceType: "app",
		ResourceID: "a1", Metadata: map[string]string{"name": "a<b>"}, CreatedAt: time.Date(2026, 12, 31, 1, 2, 3, 4000, time.UTC)})
	lines, err := jsonLines([]Event{event, eventOf("o1", db.AuditExportEvent{ID: 8, Action: "x"})})
	want := `{"schema":"norix.audit.v1","id":7,"time":"2026-12-31T01:02:03.000004Z","organization_id":"o1","action":"app.deployed","actor":{"id":"u1","email":"ana@example.com"},"resource":{"type":"app","id":"a1"},"details":{"name":"a<b>"}}
{"schema":"norix.audit.v1","id":8,"time":"0001-01-01T00:00:00Z","organization_id":"o1","action":"x","actor":{"id":"","email":""},"resource":{"type":"","id":""},"details":{}}
`
	if err != nil || string(lines) != want {
		t.Fatalf("%v\n%s", err, lines)
	}
	line, err := syslogLine(event)
	if err != nil || !strings.HasPrefix(line, `<109>1 2026-12-31T01:02:03.000004Z - norix - app.deployed - {"schema"`) || strings.Contains(line, "\n") {
		t.Fatalf("%v %q", err, line)
	}
	// The same as in the agent, checked with openssl.
	if got := signature("key", 10, []byte("{\"a\":1}\n")); got != "t=10,v1=980f3eeceadb76e39beae39d0a24ea9bc61ca4c3fdd33916813ee27de3b2b58f" {
		t.Fatal(got)
	}
}

func TestSyslogChecksTheCertificate(t *testing.T) {
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	server := httptest.NewUnstartedServer(nil)
	server.StartTLS()
	certificate := server.TLS.Certificates[0]
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	server.Close()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	got := make(chan string, 2)
	go func() {
		for range 2 {
			var connection net.Conn
			if connection, err = listener.Accept(); err != nil {
				return
			}
			text, _ := io.ReadAll(connection)
			connection.Close()
			got <- string(text)
		}
	}()
	sink := db.AuditSink{Kind: "syslog", Config: db.AuditSinkConfig{Address: listener.Addr().String()}}
	events := []Event{{Schema: Schema, ID: 1, Time: "2026-12-31T00:00:00Z", Action: "a"}}
	if err := syslog(t.Context(), sink, events, nil); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("an unknown certificate: %v", err)
	}
	<-got
	if err := syslog(t.Context(), sink, events, &tls.Config{RootCAs: roots}); err != nil {
		t.Fatal(err)
	}
	if text := <-got; !strings.Contains(text, "<109>1 ") {
		t.Fatalf("%q", text)
	}
}

// receiver is a webhook and an S3 server that remember what arrived.
type receiver struct {
	mu      sync.Mutex
	down    bool
	secret  string
	ids     []int64
	objects map[string][]byte
	bad     int
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	body, _ := io.ReadAll(q.Body)
	switch {
	case r.down:
		http.Error(w, "", http.StatusBadGateway)
	case strings.HasPrefix(q.URL.Path, "/bucket/"):
		switch q.Method {
		case http.MethodPut:
			r.objects[q.URL.Path] = body
		case http.MethodGet:
			_, _ = w.Write(r.objects[q.URL.Path])
		case http.MethodDelete:
			delete(r.objects, q.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		var stamp int64
		_, _ = fmt.Sscanf(q.Header.Get("X-Norix-Signature"), "t=%d,", &stamp)
		if signature(r.secret, stamp, body) != q.Header.Get("X-Norix-Signature") {
			r.bad++
		}
		r.ids = append(r.ids, idsOf(body)...)
	}
}

func idsOf(body []byte) (ids []int64) {
	for line := range strings.Lines(string(body)) {
		var event Event
		_ = json.Unmarshal([]byte(line), &event)
		ids = append(ids, event.ID)
	}
	return ids
}

func (r *receiver) set(down bool) { r.mu.Lock(); r.down = down; r.mu.Unlock() }

func (r *receiver) received() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ids)
}

func TestNothingIsLost(t *testing.T) {
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Migrate(ownerURL))
	open := func(open func(context.Context, string) (*pgxpool.Pool, error), url string) *pgxpool.Pool {
		pool, err := open(ctx, url)
		must(err)
		t.Cleanup(pool.Close)
		return pool
	}
	admin, app, system := open(db.Open, ownerURL), open(db.Open, appURL), open(db.OpenSystem, ownerURL)
	var orgs [2]string
	for i := range orgs {
		must(admin.QueryRow(ctx, `INSERT INTO organizations (name, slug) VALUES ('Audit', 'audit-' || gen_random_uuid()) RETURNING id::text`).Scan(&orgs[i]))
	}
	org, other := orgs[0], orgs[1]
	write := func(organization string, count int) {
		t.Helper()
		for range count {
			must(db.RecordAudit(ctx, app, organization, "test.done", "test", "1", db.AuditActor{}, nil))
		}
	}
	written := func(action string) (ids []int64) {
		t.Helper()
		rows, err := admin.Query(ctx, `SELECT id FROM audit_events WHERE organization_id = $1::uuid AND action = $2 ORDER BY id`, org, action)
		must(err)
		defer rows.Close()
		for rows.Next() {
			var id int64
			must(rows.Scan(&id))
			ids = append(ids, id)
		}
		return ids
	}
	// A turn of a panel that has just started: it only knows what is in the database.
	turn := func() {
		t.Helper()
		_, err := admin.Exec(ctx, `UPDATE audit_sinks SET next_try_at = NOW()`)
		must(err)
		sinks, err := db.DueAuditSinks(ctx, system)
		must(err)
		for _, sink := range sinks {
			must(Turn(ctx, system, sink))
		}
	}
	r := &receiver{objects: map[string][]byte{}}
	server := httptest.NewServer(r)
	defer server.Close()

	write(org, 3) // before the sink: they do not go
	sink, secret, err := db.SaveAuditSink(ctx, app, org, db.AuditSink{Name: "siem", Kind: "webhook", Enabled: true, Config: db.AuditSinkConfig{Address: server.URL + "/in?key=url-s3cret"}}, db.AuditActor{})
	must(err)
	if secret == "" || strings.Contains(sink.Target, "s3cret") {
		t.Fatalf("secret %q, target %q", secret, sink.Target)
	}
	r.secret = secret
	write(org, 4)
	write(other, 2)

	// A transaction that takes its number first and ends last.
	slow, err := app.Begin(ctx)
	must(err)
	must(db.WithTenant(ctx, slow, org))
	_, err = slow.Exec(ctx, `INSERT INTO audit_events (organization_id, action, resource_type) VALUES ($1::uuid, 'test.done', 'slow')`, org)
	must(err)
	write(org, 2)
	turn()
	must(slow.Commit(ctx))
	turn()
	want := append(written("test.done")[3:], written("audit_sink.saved")...)
	slices.Sort(want)
	got := r.received()
	slices.Sort(got)
	if !slices.Equal(got, want) || len(got) != 8 {
		t.Fatalf("got %v, want %v", got, want)
	}

	// It is down for a while, and more events than fit in one batch wait.
	r.set(true)
	_, err = admin.Exec(ctx, `INSERT INTO audit_events (organization_id, action, resource_type) SELECT $1::uuid, 'test.many', 'test' FROM generate_series(1, 1200)`, org)
	must(err)
	turn()
	list, err := db.ListAuditSinks(ctx, app, org)
	must(err)
	if list[0].Waiting != 1200 || !strings.Contains(list[0].LastError, "502") {
		t.Fatalf("%+v", list[0])
	}
	// An hour later somebody has to know it, once.
	_, err = admin.Exec(ctx, `UPDATE audit_events SET created_at = NOW() - INTERVAL '1 hour' WHERE organization_id = $1::uuid AND action = 'test.many'`, org)
	must(err)
	turn()
	turn()
	var alerts int
	must(admin.QueryRow(ctx, `SELECT count(*) FROM ops_alert_events WHERE organization_id = $1::uuid AND kind = 'export.late'`, org).Scan(&alerts))
	if alerts != 1 {
		t.Fatalf("%d alerts", alerts)
	}
	r.set(false)
	turn()
	got = r.received()[8:]
	if !slices.Equal(got, written("test.many")) {
		t.Fatalf("%d of 1200 arrived, or not in order", len(got))
	}
	if r.bad != 0 {
		t.Fatalf("%d wrong signatures", r.bad)
	}
	if list, err := db.ListAuditSinks(ctx, app, org); err != nil || list[0].Waiting != 0 || list[0].LastError != "" || list[0].Sent != 1208 {
		t.Fatalf("%+v, %v", list, err)
	}

	// S3: one object for each batch, and it waits to have more events.
	_, _, err = db.SaveAuditSink(ctx, app, org, db.AuditSink{Name: "archive", Kind: "s3", Enabled: true,
		Config: db.AuditSinkConfig{Address: server.URL, Bucket: "bucket", Prefix: "/audit/", AccessKeyID: "a", SecretKey: "s"}}, db.AuditActor{})
	must(err)
	write(org, 5)
	turn()
	if len(r.objects) != 0 {
		t.Fatalf("it did not wait: %v", r.objects)
	}
	_, err = admin.Exec(ctx, `UPDATE audit_events SET created_at = '2026-12-30T10:00:00Z' WHERE organization_id = $1::uuid AND action = 'test.done'`, org)
	must(err)
	turn()
	for name, body := range r.objects {
		if len(r.objects) != 1 || !strings.HasPrefix(name, "/bucket/audit/"+org+"/2026/12/3") || path.Ext(name) != ".jsonl" || len(idsOf(body)) != 6 {
			t.Fatalf("%s: %s", name, body)
		}
	}

	// Another organization.
	if list, err := db.ListAuditSinks(ctx, app, other); err != nil || len(list) != 0 {
		t.Fatalf("the other organization sees %v, %v", list, err)
	}
	if err := db.DeleteAuditSink(ctx, app, other, sink.ID, db.AuditActor{}); err != db.ErrAuditSinkNotFound {
		t.Fatalf("the other organization deletes: %v", err)
	}
	sink.Config = db.AuditSinkConfig{Address: server.URL + "/stolen"}
	if _, _, err := db.SaveAuditSink(ctx, app, other, sink, db.AuditActor{}); err != db.ErrAuditSinkNotFound {
		t.Fatalf("the other organization changes: %v", err)
	}
	var saved string
	must(admin.QueryRow(ctx, `SELECT string_agg(row_to_json(s)::text || encode(config_ciphertext, 'escape'), '') || (SELECT string_agg(metadata::text, '') FROM audit_events WHERE organization_id = $1::uuid) FROM audit_sinks s`, org).Scan(&saved))
	if strings.Contains(saved, "s3cret") || strings.Contains(saved, secret) {
		t.Fatal("a key is saved in clear text")
	}
	for _, address := range []string{"http://203.0.113.5", "https://10.0.0.1", "https://169.254.169.254/x"} {
		if _, _, err := db.SaveAuditSink(ctx, app, org, db.AuditSink{Name: "x", Kind: "webhook", Config: db.AuditSinkConfig{Address: address}}, db.AuditActor{}); err == nil {
			t.Errorf("%s was accepted", address)
		}
	}
}
