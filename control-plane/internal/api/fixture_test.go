package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
	"github.com/jackc/pgx/v5/pgxpool"
)

// apiFixture is an organization in a real database, behind the same authentication as the server.
type apiFixture struct {
	t           *testing.T
	ctx         context.Context
	app, system *pgxpool.Pool
	org, stamp  string
	url         string
	api         http.Handler
}

func newAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	f := &apiFixture{t: t, ctx: context.Background(), stamp: time.Now().Format("150405.000000")}
	f.must(db.Migrate(ownerURL))
	var err error
	f.app, err = db.Open(f.ctx, appURL)
	f.must(err)
	t.Cleanup(f.app.Close)
	f.system, err = db.OpenSystem(f.ctx, ownerURL)
	f.must(err)
	t.Cleanup(f.system.Close)
	f.org = f.newOrg("first")

	server := connect.NewServer(WithAuthentication(f.system))
	paasv1connect.RegisterAuthServiceHandler(server, NewAuthService(f.app, f.system))
	paasv1connect.RegisterTeamServiceHandler(server, NewTeamService(f.app))
	paasv1connect.RegisterWorkloadServiceHandler(server, NewWorkloadService(f.app))
	paasv1connect.RegisterDatabaseServiceHandler(server, NewDatabaseService(f.app))
	paasv1connect.RegisterSandboxServiceHandler(server, NewSandboxService(f.app))
	paasv1connect.RegisterProjectServiceHandler(server, NewProjectService(f.app))
	paasv1connect.RegisterJobServiceHandler(server, NewJobService(f.app))
	paasv1connect.RegisterWasmServiceHandler(server, NewWasmService(f.app))
	paasv1connect.RegisterAgentServiceHandler(server, NewAgentService(f.app, f.system))
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	f.api = mux
	listener := httptest.NewServer(mux)
	t.Cleanup(listener.Close)
	f.url = listener.URL
	return f
}

func (f *apiFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *apiFixture) newOrg(name string) (id string) {
	f.t.Helper()
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id::text`, name, name+f.stamp).Scan(&id))
	return id
}

// login creates a person and returns the email and the token of a session.
func (f *apiFixture) login(org, role string) (email, token string) {
	f.t.Helper()
	token, hash, err := auth.NewSessionToken()
	f.must(err)
	email = role + org[:8] + f.stamp + "@example.com"
	var user string
	f.must(f.system.QueryRow(f.ctx, `
		INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
		VALUES ($1::uuid, $2, $2, $3, $3, 'x') RETURNING id::text`, org, email, role).Scan(&user))
	f.must(db.CreateSession(f.ctx, f.system, org, user, hash, time.Now().Add(time.Hour)))
	return email, token
}

// call sends one request as the CLI does and returns the status and the body.
func (f *apiFixture) call(token, procedure, body string) (int, string) {
	f.t.Helper()
	request, err := http.NewRequest(http.MethodPost, f.url+"/v1."+procedure, strings.NewReader(body))
	f.must(err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	f.must(err)
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)
	f.must(err)
	return response.StatusCode, string(answer)
}

func (f *apiFixture) project(name string) (id, team string) {
	f.t.Helper()
	project, err := db.CreateProject(f.ctx, f.app, f.org, name, db.AuditActor{})
	f.must(err)
	f.must(f.system.QueryRow(f.ctx, `SELECT team_id::text FROM projects WHERE id = $1::uuid`, project.ID).Scan(&team))
	return project.ID, team
}
