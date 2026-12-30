package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitprovider"
	"github.com/jackc/pgx/v5/pgxpool"
)

// GitConnections is the REST API of the connected accounts of GitHub, GitLab and Gitea (#327).
type GitConnections struct{ AppPool, SystemPool *pgxpool.Pool }

func (g GitConnections) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/git/connections", g.handle(false, g.list))
	mux.HandleFunc("POST /api/git/connections", g.handle(true, g.connect))
	mux.HandleFunc("DELETE /api/git/connections/{id}", g.handle(true, g.disconnect))
	mux.HandleFunc("GET /api/git/connections/{id}/repositories", g.handle(true, g.repositories))
	mux.HandleFunc("GET /api/git/connections/{id}/branches", g.handle(true, g.branches))
	mux.HandleFunc("POST /api/git/github/start", g.handle(true, g.startGitHub))
	mux.HandleFunc("POST /api/git/github/finish", g.handle(true, g.finishGitHub))
	mux.HandleFunc("GET /api/apps/{id}/git", g.handle(false, g.getLink))
	mux.HandleFunc("PUT /api/apps/{id}/git", g.handle(true, g.putLink))
	mux.HandleFunc("POST /hooks/git/{id}", g.webhook)
}

type gitRequest struct {
	*http.Request
	org   string
	user  string
	actor db.AuditActor
}

func (r gitRequest) read(into any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(into); err != nil {
		return errBadGitRequest
	}
	return nil
}

var (
	errNoApp         = errors.New("app not found")
	errBadGitRequest = errors.New("the request is not valid")
	errNoPublicURL   = errors.New("Norix does not know its own address: set NORIX_PUBLIC_URL on the server of the panel, with https://")
)

func (g GitConnections) handle(change bool, answer func(context.Context, gitRequest) (any, error)) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, g.SystemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		// Also to look at the repositories: their names can be private.
		if change && requireMutator(identity) != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), time.Minute)
		defer cancel()
		body, err := answer(ctx, gitRequest{Request: request, org: identity.OrganizationID, user: identity.UserID, actor: actorOf(identity)})
		var problem *gitprovider.Error
		switch {
		case err == nil:
			response.Header().Set("Cache-Control", "no-store")
			writeJSON(response, body)
		case errors.Is(err, db.ErrGitConnectionNotFound), errors.Is(err, errNoApp):
			http.Error(response, err.Error(), http.StatusNotFound)
		case errors.As(err, &problem), errors.Is(err, db.ErrGitState), errors.Is(err, db.ErrGitConnected), errors.Is(err, db.ErrGitPreviewTaken), errors.Is(err, errBadGitRequest), errors.Is(err, errNoPublicURL):
			http.Error(response, err.Error(), http.StatusBadRequest)
		default:
			http.Error(response, internalError("git connection", err).Error(), http.StatusInternalServerError)
		}
	}
}

func (g GitConnections) list(ctx context.Context, r gitRequest) (any, error) {
	list, err := db.ListGitConnections(ctx, g.AppPool, r.org)
	for i, item := range list {
		if item.Ready {
			continue
		}
		// The person may have come back from GitHub. Nobody can give another installation: GitHub says which it is.
		if installation, found, askErr := item.App.Installation(ctx); askErr == nil && found {
			list[i].Ready = true
			err = errors.Join(err, db.SetGitInstallation(ctx, g.AppPool, r.org, item.ID, installation.ID))
		}
	}
	return map[string]any{"connections": list}, err
}

// panelURL is where GitHub, GitLab and Gitea find this panel.
func panelURL(request *http.Request) (string, error) {
	address := publicBaseURL(request)
	if parsed, err := url.Parse(address); err != nil || parsed.Scheme != "https" {
		return "", errNoPublicURL
	}
	return address, nil
}

func hookAddress(panel, connectionID string) string { return panel + "/hooks/git/" + connectionID }

// connect is for GitLab and Gitea, with an access key.
func (g GitConnections) connect(ctx context.Context, r gitRequest) (any, error) {
	var in struct{ Provider, Address, Key string }
	if err := r.read(&in); err != nil {
		return nil, err
	}
	if in.Key = strings.TrimSpace(in.Key); in.Key == "" || in.Provider != gitprovider.GitLab && in.Provider != gitprovider.Gitea {
		return nil, errBadGitRequest
	}
	address, err := gitprovider.Address(in.Address)
	if err != nil {
		return nil, err
	}
	server, err := gitprovider.New(in.Provider, address, in.Key)
	if err != nil {
		return nil, err
	}
	account, err := server.Account(ctx)
	if err != nil {
		return nil, err
	}
	// Say now that the key cannot read the repositories, and not later.
	if _, _, err := server.Repositories(ctx); err != nil {
		return nil, err
	}
	return db.SaveGitConnection(ctx, g.AppPool, r.org, db.GitConnection{
		Provider: in.Provider, Address: address, Account: account, Key: in.Key, WebhookSecret: rand.Text(),
	}, r.actor)
}

// startGitHub answers with a form that the browser of the person sends to GitHub, which makes an App for this panel.
func (g GitConnections) startGitHub(ctx context.Context, r gitRequest) (any, error) {
	var in struct{ Organization string }
	if err := r.read(&in); err != nil {
		return nil, err
	}
	panel, err := panelURL(r.Request)
	if err != nil {
		return nil, err
	}
	state, id, err := db.NewGitState(ctx, g.AppPool, r.org, r.user)
	if err != nil {
		return nil, err
	}
	place := "/settings/apps/new"
	if organization := strings.TrimSpace(in.Organization); organization != "" {
		place = "/organizations/" + url.PathEscape(organization) + place
	}
	// The name of an App is unique in all of GitHub.
	name := "Norix " + rand.Text()[:8]
	return map[string]any{
		"url": gitprovider.GitHubURL() + place + "?state=" + state, "manifest": gitprovider.Manifest(name, panel, hookAddress(panel, id)),
	}, nil
}

// finishGitHub is for the person who comes back with the code of the new App. It says where to choose the repositories.
func (g GitConnections) finishGitHub(ctx context.Context, r gitRequest) (any, error) {
	var in struct{ State, Code string }
	if err := r.read(&in); err != nil {
		return nil, err
	}
	id, err := db.UseGitState(ctx, g.AppPool, r.org, r.user, in.State)
	if err != nil {
		return nil, err
	}
	app, err := gitprovider.FinishApp(ctx, in.Code)
	if err != nil {
		return nil, err
	}
	return db.SaveGitConnection(ctx, g.AppPool, r.org, db.GitConnection{
		ID: id, Provider: gitprovider.GitHub, Address: gitprovider.GitHubURL(), Account: app.Owner.Login,
		App: gitprovider.App{ID: app.ID, Slug: app.Slug}, Key: app.PrivateKey, WebhookSecret: app.WebhookSecret,
	}, r.actor)
}

func (g GitConnections) disconnect(ctx context.Context, r gitRequest) (any, error) {
	connection, err := db.GetGitConnection(ctx, g.AppPool, r.org, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	repositories, err := db.ListGitRepositories(ctx, g.AppPool, r.org, connection.ID)
	if err != nil {
		return nil, err
	}
	// First here: a server that does not answer must not keep the account connected.
	if err := db.DeleteGitConnection(ctx, g.AppPool, r.org, connection.ID, r.actor); err != nil {
		return nil, err
	}
	clean := g.cleanUp(ctx, connection, repositories, hookAddress(publicBaseURL(r.Request), connection.ID))
	if clean != nil {
		slog.Warn("something of Norix stays in the account", "provider", connection.Provider, "account", connection.Account, "error", clean)
	}
	return map[string]bool{"clean": clean == nil}, nil
}

// cleanUp takes away what Norix put in the account.
func (g GitConnections) cleanUp(ctx context.Context, connection db.GitConnection, repositories []db.GitRepository, hook string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if connection.Provider == gitprovider.GitHub {
		return connection.App.Uninstall(ctx)
	}
	server, err := connection.Server()
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range repositories {
		repository := gitprovider.Repository{ID: item.ID, Name: item.Name}
		failures = append(failures, server.RemoveHook(ctx, repository, hook))
		if item.KeyID != 0 {
			failures = append(failures, server.RemoveKey(ctx, repository, item.KeyID))
		}
	}
	return errors.Join(failures...)
}

func (g GitConnections) repositories(ctx context.Context, r gitRequest) (any, error) {
	connection, err := db.GetGitConnection(ctx, g.AppPool, r.org, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	server, err := connection.Server()
	if err != nil {
		return nil, err
	}
	list, total, err := server.Repositories(ctx)
	return map[string]any{"repositories": list, "total": total}, err
}

func (g GitConnections) branches(ctx context.Context, r gitRequest) (any, error) {
	connection, err := db.GetGitConnection(ctx, g.AppPool, r.org, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("repository"), 10, 64)
	if err != nil {
		return nil, errBadGitRequest
	}
	server, err := connection.Server()
	if err != nil {
		return nil, err
	}
	repository, err := server.Repository(ctx, id)
	if err != nil {
		return nil, err
	}
	names, err := server.Branches(ctx, repository)
	return map[string]any{"branches": names}, err
}

func (g GitConnections) getLink(ctx context.Context, r gitRequest) (any, error) {
	link, err := db.GetGitLink(ctx, g.AppPool, r.org, r.PathValue("id"))
	return map[string]any{"link": link}, err
}

// putLink gives an app the code of a repository, and says when Norix deploys it alone.
func (g GitConnections) putLink(ctx context.Context, r gitRequest) (any, error) {
	var in db.GitLink
	if err := r.read(&in); err != nil {
		return nil, err
	}
	in.WorkloadID = r.PathValue("id")
	workload, err := db.GetWorkload(ctx, g.AppPool, r.org, in.WorkloadID)
	if err != nil {
		return nil, errNoApp
	}
	if workload.StackID != "" {
		return nil, errBadGitRequest
	}
	connection, err := db.GetGitConnection(ctx, g.AppPool, r.org, in.ConnectionID)
	if err != nil {
		return nil, err
	}
	if err := g.useRepository(ctx, r, connection, in); err != nil {
		return nil, err
	}
	if err := db.SaveGitLink(ctx, g.AppPool, r.org, in, r.actor); err != nil {
		return nil, err
	}
	return g.getLink(ctx, r)
}

// useRepository checks that the account has it, and prepares what its changes and its private code need.
func (g GitConnections) useRepository(ctx context.Context, r gitRequest, connection db.GitConnection, in db.GitLink) error {
	server, err := connection.Server()
	if err != nil {
		return err
	}
	repository, err := server.Repository(ctx, in.RepositoryID)
	if err != nil {
		return err
	}
	if connection.Provider != gitprovider.GitHub && (in.OnPush || in.OnPullRequest) {
		panel, err := panelURL(r.Request)
		if err != nil {
			return err
		}
		if err := server.EnsureHook(ctx, repository, hookAddress(panel, connection.ID), gitprovider.HookSecret(connection.WebhookSecret, repository.ID)); err != nil {
			return err
		}
	}
	known, err := db.ListGitRepositories(ctx, g.AppPool, r.org, connection.ID)
	if err != nil {
		return err
	}
	saved := db.GitRepository{ID: repository.ID, Name: repository.Name, CloneURL: repository.CloneURL}
	for _, item := range known {
		if item.ID == repository.ID && item.CloneURL == saved.CloneURL && (item.KeyID != 0) == repository.NeedsKey {
			return nil
		}
	}
	key, host := "", ""
	if repository.NeedsKey {
		if host, err = gitprovider.KnownHost(ctx, repository.CloneURL); err != nil {
			return err
		}
		var public string
		if public, key, err = db.NewSSHKey(); err != nil {
			return err
		}
		if saved.KeyID, err = server.AddKey(ctx, repository, public); err != nil {
			return err
		}
	}
	return db.SaveGitRepository(ctx, g.AppPool, r.org, connection.ID, saved, key, host)
}

// webhook is what GitHub, GitLab and Gitea call when something changes.
func (g GitConnections) webhook(response http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	connection, err := db.FindGitConnection(ctx, g.SystemPool, request.PathValue("id"))
	if errors.Is(err, db.ErrGitConnectionNotFound) {
		http.Error(response, "invalid signature", http.StatusUnauthorized)
		return
	}
	if err != nil {
		slog.Error("find git connection", "error", err)
		http.Error(response, "internal error", http.StatusInternalServerError)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(response, request.Body, 5<<20))
	if err != nil {
		http.Error(response, "read body", http.StatusBadRequest)
		return
	}
	secret, sender := connection.WebhookSecret, int64(0)
	if connection.Provider != gitprovider.GitHub {
		sender = gitprovider.Sender(body)
		secret = gitprovider.HookSecret(secret, sender)
	}
	if !gitprovider.Verify(connection.Provider, secret, request.Header, body) {
		http.Error(response, "invalid signature", http.StatusUnauthorized)
		return
	}
	event, err := gitprovider.Parse(connection.Provider, request.Header, body)
	if err != nil {
		http.Error(response, "invalid json", http.StatusBadRequest)
		return
	}
	if sender != 0 {
		event.Repository = sender
	}
	done := 0
	if event.Kind != "" {
		if done, err = g.apply(ctx, connection, event); err != nil {
			slog.Error("git event", "provider", connection.Provider, "repository", event.Repository, "kind", event.Kind, "error", err)
			http.Error(response, "Norix could not do this; its log has the reason", http.StatusInternalServerError)
			return
		}
	}
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(response).Encode(map[string]int{"apps": done})
}

func (g GitConnections) apply(ctx context.Context, connection db.GitConnection, event gitprovider.Event) (done int, err error) {
	links, err := db.GitLinksOf(ctx, g.AppPool, connection.TenantID, connection.ID, event.Repository)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, link := range links {
		var did bool
		switch {
		case event.Kind == "push" && link.OnPush:
			did, err = g.deployPush(ctx, connection.TenantID, link, event.Branch)
		case event.Kind != "push" && link.OnPullRequest:
			did, err = g.preview(ctx, connection, link, event)
		}
		if did {
			done++
		}
		failures = append(failures, err)
	}
	return done, errors.Join(failures...)
}

func (g GitConnections) deployPush(ctx context.Context, tenantID string, link db.GitLink, branch string) (bool, error) {
	app, err := db.GetWorkload(ctx, g.AppPool, tenantID, link.WorkloadID)
	if err != nil {
		return false, err
	}
	if branch != firstNonEmpty(strings.TrimPrefix(app.GitRef, "refs/heads/"), "main") {
		return false, nil
	}
	_, err = db.CreateBuild(ctx, g.AppPool, tenantID, app.ID, app.GitURL, branch, app.DockerfilePath, app.ContainerPort, nil, db.AuditActor{Email: link.Provider + "-webhook"})
	return err == nil, err
}

func (g GitConnections) preview(ctx context.Context, connection db.GitConnection, link db.GitLink, event gitprovider.Event) (bool, error) {
	app, err := db.GetWorkload(ctx, g.AppPool, connection.TenantID, link.WorkloadID)
	if err != nil {
		return false, err
	}
	name := link.Repository
	if connection.Provider != gitprovider.GitHub {
		// The same name can be in several servers.
		address, _ := url.Parse(connection.Address)
		name = address.Host + "/" + name
	}
	repository := gitprovider.Repository{ID: link.RepositoryID, Name: link.Repository}
	comment := func(ctx context.Context, id int64, text string) (int64, error) {
		if connection.Provider == gitprovider.GitHub {
			return connection.App.Write(repository.ID).Comment(ctx, repository, event.Number, id, text)
		}
		server, err := connection.Server()
		if err != nil {
			return 0, err
		}
		return server.Comment(ctx, repository, event.Number, id, text)
	}
	if event.Kind == "close" {
		return true, destroyPreview(ctx, g.AppPool, connection.TenantID, app.ProjectID, name, event.Number, comment)
	}
	// Anyone can open one, and a preview runs its code on the servers of Norix (#350).
	if event.Fork || !gitprovider.IsCommit(event.Commit) {
		return false, nil
	}
	environment, err := db.PreviewEnvironment(ctx, g.AppPool, connection.TenantID, app.ProjectID)
	if err != nil {
		return false, err
	}
	_, err = deployPreview(ctx, g.AppPool, connection.TenantID, previewRequest{
		projectID: app.ProjectID, environmentID: environment, repo: name, number: event.Number, url: event.URL,
		gitURL: app.GitURL, ref: event.Commit, dockerfile: app.DockerfilePath, port: app.ContainerPort, comment: comment,
		link: func(ctx context.Context, workloadID string) error {
			return db.SaveGitLink(ctx, g.AppPool, connection.TenantID, db.GitLink{
				WorkloadID: workloadID, ConnectionID: connection.ID, RepositoryID: link.RepositoryID,
			}, db.AuditActor{Email: link.Provider + "-webhook"})
		},
	})
	if errors.Is(err, errPreviewOverQuota) {
		slog.Warn("a pull request has no preview", "repository", name, "number", event.Number, "error", err)
		_, _ = comment(ctx, 0, "## Norix preview\n\nThis pull request has no preview: it does not fit in the limits of the team.")
		return false, nil
	}
	return err == nil, err
}
