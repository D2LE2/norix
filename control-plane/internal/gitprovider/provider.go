// Package gitprovider talks with the API of GitHub, GitLab and Gitea (#327).
package gitprovider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

const (
	GitHub = "github"
	GitLab = "gitlab"
	Gitea  = "gitea"
)

// maxRepositories is how many a person can choose from. An account with more limits its key.
const maxRepositories = 1000

// Error has a text for the user.
type Error struct {
	Status int
	text   string
}

func (e *Error) Error() string { return e.text }

func problem(format string, args ...any) error { return &Error{text: fmt.Sprintf(format, args...)} }

type Repository struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	CloneURL      string `json:"clone_url"`
	// HTTPS is the address for a key of the account, also when CloneURL is another one.
	HTTPS string `json:"-"`
	// NeedsKey: CloneURL is of SSH, for a key that only reads this repository.
	NeedsKey bool `json:"-"`
}

// Server is one of them, for one account.
type Server struct {
	Provider string
	api      string
	client   *http.Client
	token    func(ctx context.Context) (string, error)
}

// Address cleans the address of a GitLab or a Gitea that a person writes. It must not reach the services
// inside the network of the panel, unless the one who runs it allows that server (NORIX_GIT_SSRF_ALLOWLIST).
func Address(text string) (string, error) {
	text = strings.TrimRight(strings.TrimSpace(text), "/")
	if text != "" && !strings.Contains(text, "://") {
		text = "https://" + text
	}
	address, err := url.Parse(text)
	if err != nil || address.Hostname() == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return "", problem("the address is not valid: it is like https://gitlab.com")
	}
	policy := gitssrf.PolicyFromEnv()
	if address.Scheme != "https" && !(address.Scheme == "http" && policy.Allows(address.Hostname())) {
		return "", problem("the address must start with https://")
	}
	if err := policy.ValidateWebhookURL(text); err != nil {
		return "", problem("Norix cannot use the address %s: it does not exist, or it is inside a private network", address.Host)
	}
	return address.Scheme + "://" + strings.ToLower(address.Host) + address.Path, nil
}

// New is for the GitLab and the Gitea of an address, with an access key.
func New(provider, address, key string) (*Server, error) {
	address, err := Address(address)
	if err != nil {
		return nil, err
	}
	api := address + "/api/v1"
	if provider == GitLab {
		api = address + "/api/v4"
	}
	return newServer(provider, api, gitssrf.PolicyFromEnv(), func(context.Context) (string, error) { return key, nil }), nil
}

func newServer(provider, api string, policy gitssrf.Policy, token func(context.Context) (string, error)) *Server {
	client := policy.HTTPClient(15 * time.Second)
	// The key goes only to the server that the person wrote.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Server{Provider: provider, api: api, client: client, token: token}
}

func (s *Server) call(ctx context.Context, method, path string, in, out any) (http.Header, error) {
	token, err := s.token(ctx)
	if err != nil {
		return nil, err
	}
	return s.callWith(ctx, token, method, path, in, out)
}

func (s *Server) callWith(ctx context.Context, token, method, path string, in, out any) (http.Header, error) {
	var body io.Reader
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, s.api+path, body)
	if err != nil {
		return nil, err
	}
	host := request.URL.Host
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "norix")
	answer, err := s.client.Do(request)
	if err != nil {
		return nil, problem("%s does not answer", host)
	}
	defer answer.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(answer.Body, 8<<20))
	if err != nil {
		return nil, problem("%s does not answer", host)
	}
	if answer.StatusCode < 200 || answer.StatusCode > 299 {
		text := fmt.Sprintf("%s answered %d", host, answer.StatusCode)
		switch answer.StatusCode {
		case http.StatusUnauthorized:
			text = fmt.Sprintf("%s does not accept the key: it is not right, or it has expired", host)
		case http.StatusForbidden:
			text = fmt.Sprintf("the key has no permission to do this in %s", host)
		case http.StatusNotFound:
			text = fmt.Sprintf("%s does not have this, or the key cannot see it", host)
		}
		return nil, &Error{Status: answer.StatusCode, text: text}
	}
	if out == nil {
		return answer.Header, nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, problem("%s did not answer like a %s", host, s.Provider)
	}
	return answer.Header, nil
}

// Account is the name of who owns the key.
func (s *Server) Account(ctx context.Context) (string, error) {
	var out struct {
		Username string `json:"username"` // GitLab
		Login    string `json:"login"`    // Gitea
	}
	if _, err := s.call(ctx, http.MethodGet, "/user", nil, &out); err != nil {
		return "", err
	}
	name := out.Username
	if s.Provider != GitLab {
		name = out.Login
	}
	if name == "" {
		return "", problem("it did not answer like a %s", s.Provider)
	}
	return name, nil
}

// rawRepository has the names of GitLab and of the others: Gitea copied the ones of GitHub.
type rawRepository struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	CloneURL      string `json:"clone_url"`
	SSHURL        string `json:"ssh_url"`
	DefaultBranch string `json:"default_branch"`
	PathName      string `json:"path_with_namespace"`
	Visibility    string `json:"visibility"`
	HTTPToRepo    string `json:"http_url_to_repo"`
	SSHToRepo     string `json:"ssh_url_to_repo"`
}

func (s *Server) repository(raw rawRepository) Repository {
	out, ssh := Repository{ID: raw.ID, Name: raw.FullName, Private: raw.Private, DefaultBranch: raw.DefaultBranch, CloneURL: raw.CloneURL}, raw.SSHURL
	if s.Provider == GitLab {
		out.Name, out.Private, out.CloneURL, ssh = raw.PathName, raw.Visibility != "public", raw.HTTPToRepo, raw.SSHToRepo
	}
	out.HTTPS = out.CloneURL
	if s.Provider != GitHub && (out.Private || !strings.HasPrefix(out.CloneURL, "https://")) {
		out.CloneURL, out.NeedsKey = ssh, true
	}
	return out
}

// Repositories returns the ones that the key can read, and how many there are.
func (s *Server) Repositories(ctx context.Context) (list []Repository, total int, err error) {
	path, size := "/user/repos?limit=50", 50
	switch s.Provider {
	case GitLab:
		path, size = "/projects?membership=true&archived=false&order_by=last_activity_at&per_page=100", 100
	case GitHub:
		path, size = "/installation/repositories?per_page=100", 100
	}
	list = []Repository{}
	for page := 1; len(list) < maxRepositories; page++ {
		var raw []rawRepository
		var header http.Header
		if s.Provider == GitHub {
			var out struct {
				Total        int             `json:"total_count"`
				Repositories []rawRepository `json:"repositories"`
			}
			_, err = s.call(ctx, http.MethodGet, fmt.Sprintf("%s&page=%d", path, page), nil, &out)
			raw, total = out.Repositories, out.Total
		} else {
			header, err = s.call(ctx, http.MethodGet, fmt.Sprintf("%s&page=%d", path, page), nil, &raw)
			total, _ = strconv.Atoi(header.Get("X-Total") + header.Get("X-Total-Count"))
		}
		if err != nil {
			return nil, 0, err
		}
		for _, item := range raw {
			list = append(list, s.repository(item))
		}
		// Gitea can have a smaller page than the one that was asked for.
		if len(raw) == 0 || len(raw) < size && (total == 0 || len(list) >= total) {
			break
		}
	}
	return list, max(total, len(list)), nil
}

func (s *Server) Repository(ctx context.Context, id int64) (Repository, error) {
	path := fmt.Sprintf("/repositories/%d", id)
	if s.Provider == GitLab {
		path = fmt.Sprintf("/projects/%d", id)
	}
	var raw rawRepository
	if _, err := s.call(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return Repository{}, err
	}
	found := s.repository(raw)
	if found.ID != id || found.Name == "" || found.CloneURL == "" {
		return Repository{}, problem("it did not answer like a %s", s.Provider)
	}
	return found, nil
}

// path is where the things of a repository are.
func (s *Server) path(repository Repository) string {
	if s.Provider == GitLab {
		return fmt.Sprintf("/projects/%d", repository.ID)
	}
	owner, name, _ := strings.Cut(repository.Name, "/")
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// Branches returns up to 200, with the default one first.
func (s *Server) Branches(ctx context.Context, repository Repository) ([]string, error) {
	names := []string{}
	if repository.DefaultBranch != "" {
		names = append(names, repository.DefaultBranch)
	}
	path := s.path(repository) + "/branches"
	if s.Provider == GitLab {
		path = s.path(repository) + "/repository/branches"
	}
	for page := 1; page <= 4; page++ {
		var out []struct {
			Name string `json:"name"`
		}
		if _, err := s.call(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=50&limit=50&page=%d", path, page), nil, &out); err != nil {
			return nil, err
		}
		for _, item := range out {
			if item.Name != repository.DefaultBranch {
				names = append(names, item.Name)
			}
		}
		if len(out) < 50 {
			break
		}
	}
	return names, nil
}

type hook struct {
	ID     int64  `json:"id"`
	URL    string `json:"url"`
	Config struct {
		URL string `json:"url"`
	} `json:"config"`
}

func (s *Server) findHook(ctx context.Context, repository Repository, address string) (int64, error) {
	var hooks []hook
	if _, err := s.call(ctx, http.MethodGet, s.path(repository)+"/hooks?per_page=100&limit=50", nil, &hooks); err != nil {
		return 0, err
	}
	for _, item := range hooks {
		if item.URL == address || item.Config.URL == address {
			return item.ID, nil
		}
	}
	return 0, nil
}

// EnsureHook makes the repository tell Norix about its changes. The App of GitHub does it on its own.
func (s *Server) EnsureHook(ctx context.Context, repository Repository, address, secret string) error {
	if s.Provider == GitHub {
		return nil
	}
	if id, err := s.findHook(ctx, repository, address); err != nil || id != 0 {
		return err
	}
	in := map[string]any{
		"type": "gitea", "active": true, "events": []string{"push", "pull_request"},
		"config": map[string]string{"url": address, "content_type": "json", "secret": secret},
	}
	if s.Provider == GitLab {
		in = map[string]any{"url": address, "token": secret, "push_events": true, "merge_requests_events": true, "enable_ssl_verification": true}
	}
	_, err := s.call(ctx, http.MethodPost, s.path(repository)+"/hooks", in, nil)
	return err
}

func (s *Server) RemoveHook(ctx context.Context, repository Repository, address string) error {
	id, err := s.findHook(ctx, repository, address)
	if err != nil || id == 0 {
		return err
	}
	_, err = s.call(ctx, http.MethodDelete, fmt.Sprintf("%s/hooks/%d", s.path(repository), id), nil, nil)
	return err
}

func (s *Server) keys(repository Repository) string {
	if s.Provider == GitLab {
		return s.path(repository) + "/deploy_keys"
	}
	return s.path(repository) + "/keys"
}

// AddKey lets a key read the repository, and nothing else.
func (s *Server) AddKey(ctx context.Context, repository Repository, public string) (id int64, err error) {
	var out struct {
		ID int64 `json:"id"`
	}
	_, err = s.call(ctx, http.MethodPost, s.keys(repository), map[string]any{
		"title": "Norix", "key": public, "can_push": false, "read_only": true,
	}, &out)
	return out.ID, err
}

func (s *Server) RemoveKey(ctx context.Context, repository Repository, id int64) error {
	_, err := s.call(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", s.keys(repository), id), nil, nil)
	return err
}

// OpenPullRequest proposes a branch. It returns its number and its page.
func (s *Server) OpenPullRequest(ctx context.Context, repository Repository, branch, into, title, text string) (number int64, page string, err error) {
	if s.Provider == GitLab {
		var out struct {
			IID    int64  `json:"iid"`
			WebURL string `json:"web_url"`
		}
		_, err = s.call(ctx, http.MethodPost, s.path(repository)+"/merge_requests", map[string]string{"source_branch": branch, "target_branch": into, "title": title, "description": text}, &out)
		return out.IID, out.WebURL, err
	}
	var out struct {
		Number  int64  `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	_, err = s.call(ctx, http.MethodPost, s.path(repository)+"/pulls", map[string]string{"head": branch, "base": into, "title": title, "body": text}, &out)
	return out.Number, out.HTMLURL, err
}

// Authorization is the header for git over HTTPS.
func (s *Server) Authorization(ctx context.Context) (string, error) {
	token, err := s.token(ctx)
	if err != nil {
		return "", err
	}
	// The name is the one that GitHub asks for, and the others take any.
	name := "x-access-token"
	if s.Provider == GitLab {
		name = "oauth2"
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(name+":"+token)), nil
}

// Comment writes in a pull request, or changes the comment that Norix wrote before. It returns its id.
func (s *Server) Comment(ctx context.Context, repository Repository, number int32, id int64, text string) (int64, error) {
	create := fmt.Sprintf("%s/issues/%d/comments", s.path(repository), number)
	change, method := fmt.Sprintf("%s/issues/comments/%d", s.path(repository), id), http.MethodPatch
	if s.Provider == GitLab {
		create = fmt.Sprintf("%s/merge_requests/%d/notes", s.path(repository), number)
		change, method = fmt.Sprintf("%s/%d", create, id), http.MethodPut
	}
	in := map[string]string{"body": text}
	if id != 0 {
		_, err := s.call(ctx, method, change, in, nil)
		var answer *Error
		if !errors.As(err, &answer) || answer.Status != http.StatusNotFound {
			return id, err
		}
		// Somebody deleted it.
	}
	var out struct {
		ID int64 `json:"id"`
	}
	_, err := s.call(ctx, http.MethodPost, create, in, &out)
	return out.ID, err
}

// GitHubURL is github.com, or the GitHub Enterprise Server of NORIX_GITHUB_URL.
func GitHubURL() string {
	if address := strings.TrimRight(strings.TrimSpace(os.Getenv("NORIX_GITHUB_URL")), "/"); address != "" {
		return address
	}
	return "https://github.com"
}

func githubAPI() string {
	if address := strings.TrimRight(strings.TrimSpace(os.Getenv("NORIX_GITHUB_API")), "/"); address != "" {
		return address
	}
	if address := GitHubURL(); address != "https://github.com" {
		return address + "/api/v3"
	}
	return "https://api.github.com"
}
