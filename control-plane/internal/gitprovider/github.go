package gitprovider

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

// App is the GitHub App that this panel made in the account of a person. Only that account can install it.
type App struct {
	ID             int64
	Slug           string
	PrivateKey     string
	InstallationID int64
}

// Manifest asks for the least that Norix needs. There is no permission to change the code.
func Manifest(name, panel, hook string) map[string]any {
	back := panel + "/repositories"
	return map[string]any{
		"name": name, "url": panel, "public": false,
		"redirect_url": back, "setup_url": back, "setup_on_update": true,
		"hook_attributes": map[string]any{"url": hook, "active": true},
		"default_permissions": map[string]string{
			"contents": "read", "metadata": "read", "pull_requests": "write",
		},
		"default_events": []string{"push", "pull_request"},
	}
}

func github(token func(context.Context) (string, error)) *Server {
	// The one who runs the panel chose the address of GitHub.
	policy := gitssrf.PolicyFromEnv()
	if address, err := url.Parse(githubAPI()); err == nil {
		policy.Allowlist = append(policy.Allowlist, address.Hostname())
	}
	return newServer(GitHub, githubAPI(), policy, token)
}

// NewApp is what GitHub gives for the code of a manifest. The code works once.
type NewApp struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	PrivateKey    string `json:"pem"`
	WebhookSecret string `json:"webhook_secret"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
}

func FinishApp(ctx context.Context, code string) (NewApp, error) {
	var out NewApp
	server := github(func(context.Context) (string, error) { return "", nil })
	if _, err := server.call(ctx, http.MethodPost, "/app-manifests/"+url.PathEscape(code)+"/conversions", nil, &out); err != nil {
		return out, err
	}
	if out.ID == 0 || out.Slug == "" || out.PrivateKey == "" || out.WebhookSecret == "" || out.Owner.Login == "" {
		return out, problem("it did not answer like a github")
	}
	return out, nil
}

// jwt proves that this panel has the App, for less than ten minutes.
func (a App) jwt(now time.Time) (string, error) {
	block, _ := pem.Decode([]byte(a.PrivateKey))
	if block == nil {
		return "", fmt.Errorf("the private key of the GitHub App is not valid")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("the private key of the GitHub App is not valid: %w", err)
	}
	claims, err := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(8 * time.Minute).Unix(), "iss": fmt.Sprint(a.ID)})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return text + "." + base64.RawURLEncoding.EncodeToString(signature), err
}

func (a App) server() *Server {
	return github(func(context.Context) (string, error) { return a.jwt(time.Now()) })
}

type Installation struct {
	ID      int64 `json:"id"`
	Account struct {
		Login string `json:"login"`
	} `json:"account"`
}

// Installation asks GitHub, so nobody can give the id of another one. false: the person did not finish.
func (a App) Installation(ctx context.Context) (Installation, bool, error) {
	var out []Installation
	if _, err := a.server().call(ctx, http.MethodGet, "/app/installations?per_page=1", nil, &out); err != nil || len(out) == 0 {
		return Installation{}, false, err
	}
	return out[0], true, nil
}

func (a App) Uninstall(ctx context.Context) error {
	if a.InstallationID == 0 {
		return nil
	}
	_, err := a.server().call(ctx, http.MethodDelete, fmt.Sprintf("/app/installations/%d", a.InstallationID), nil, nil)
	return err
}

// token works for one hour, only for these permissions, and only for one repository when it says which.
func (a App) token(ctx context.Context, repository int64, permissions map[string]string) (string, error) {
	if a.InstallationID == 0 {
		return "", problem("choose the repositories in GitHub first")
	}
	in := map[string]any{"permissions": permissions}
	if repository != 0 {
		in["repository_ids"] = []int64{repository}
	}
	var out struct {
		Token string `json:"token"`
	}
	if _, err := a.server().call(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", a.InstallationID), in, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", problem("it did not answer like a github")
	}
	return out.Token, nil
}

// CloneToken is for the node that builds: it reads one repository, for one hour.
func (a App) CloneToken(ctx context.Context, repository int64) (string, error) {
	return a.token(ctx, repository, map[string]string{"contents": "read"})
}

// Once gives a server whose token is only for this repository and these permissions, and ends it when work returns:
// the one of GitHub would be good for an hour.
func (a App) Once(ctx context.Context, repository int64, permissions map[string]string, work func(*Server) error) error {
	token, err := a.token(ctx, repository, permissions)
	if err != nil {
		return err
	}
	server := github(func(context.Context) (string, error) { return token, nil })
	err = work(server)
	if _, endErr := server.call(context.WithoutCancel(ctx), http.MethodDelete, "/installation/token", nil, nil); endErr != nil && err == nil {
		slog.Warn("a token of GitHub stays until its hour ends", "error", endErr)
	}
	return err
}

// Read is for the lists of the panel.
func (a App) Read() *Server {
	return github(func(ctx context.Context) (string, error) {
		return a.token(ctx, 0, map[string]string{"contents": "read", "metadata": "read"})
	})
}

// Write is for the comments of the pull requests of a repository.
func (a App) Write(repository int64) *Server {
	return github(func(ctx context.Context) (string, error) {
		return a.token(ctx, repository, map[string]string{"pull_requests": "write"})
	})
}
