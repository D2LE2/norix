package gitprovider

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// Event is what a repository says, in the words of Norix.
type Event struct {
	Kind       string // push, open, close; empty: nothing to do
	Repository int64
	// Of a push.
	Branch string
	// Of a pull request. Fork: its code is of someone who may not be of the project.
	Number int32
	Commit string
	URL    string
	Fork   bool
}

// HookSecret is the one of the webhook of a repository: who can read it there cannot speak for another one.
func HookSecret(secret string, repository int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "repository %d", repository)
	return hex.EncodeToString(mac.Sum(nil))
}

// Sender is the repository that a message says it is from. It is not true until Verify says so.
func Sender(body []byte) int64 {
	var in struct {
		Repository struct {
			ID int64 `json:"id"`
		} `json:"repository"`
		Project struct {
			ID int64 `json:"id"`
		} `json:"project"`
	}
	_ = json.Unmarshal(body, &in)
	return max(in.Repository.ID, in.Project.ID)
}

var commit = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// IsCommit is false for any other thing that git can get, such as the branch of a pull request of a fork.
func IsCommit(text string) bool { return commit.MatchString(text) }

// Verify says if the one who knows the secret sent this. GitLab sends the secret itself.
func Verify(provider, secret string, header http.Header, body []byte) bool {
	if secret == "" {
		return false
	}
	if provider == GitLab {
		return subtle.ConstantTimeCompare([]byte(header.Get("X-Gitlab-Token")), []byte(secret)) == 1
	}
	signature := header.Get("X-Gitea-Signature")
	if provider == GitHub {
		var found bool
		if signature, found = strings.CutPrefix(header.Get("X-Hub-Signature-256"), "sha256="); !found {
			return false
		}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	got, err := hex.DecodeString(signature)
	return err == nil && hmac.Equal(got, mac.Sum(nil))
}

func Parse(provider string, header http.Header, body []byte) (Event, error) {
	if provider == GitLab {
		return parseGitLab(header.Get("X-Gitlab-Event"), body)
	}
	name := header.Get("X-GitHub-Event")
	if provider == Gitea {
		name = header.Get("X-Gitea-Event")
	}
	var in struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		Action     string `json:"action"`
		Number     int32  `json:"number"`
		Repository struct {
			ID int64 `json:"id"`
		} `json:"repository"`
		Pull struct {
			URL  string `json:"html_url"`
			Head struct {
				Commit     string `json:"sha"`
				Repository *struct {
					ID int64 `json:"id"`
				} `json:"repo"`
			} `json:"head"`
		} `json:"pull_request"`
	}
	if name != "push" && name != "pull_request" {
		return Event{}, nil
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Event{}, err
	}
	if name == "push" {
		return push(in.Repository.ID, in.Ref, in.After), nil
	}
	event := Event{
		Repository: in.Repository.ID, Number: in.Number, Commit: in.Pull.Head.Commit, URL: in.Pull.URL,
		// Without a repository, the fork was deleted.
		Fork: in.Pull.Head.Repository == nil || in.Pull.Head.Repository.ID != in.Repository.ID,
	}
	switch in.Action {
	case "opened", "reopened", "synchronize", "synchronized", "ready_for_review":
		event.Kind = "open"
	case "closed":
		event.Kind = "close"
	}
	return event, nil
}

func parseGitLab(name string, body []byte) (Event, error) {
	var in struct {
		Ref     string `json:"ref"`
		After   string `json:"after"`
		Project struct {
			ID int64 `json:"id"`
		} `json:"project"`
		Merge struct {
			Number int32  `json:"iid"`
			Action string `json:"action"`
			URL    string `json:"url"`
			Source int64  `json:"source_project_id"`
			Target int64  `json:"target_project_id"`
			Before string `json:"oldrev"`
			Commit struct {
				ID string `json:"id"`
			} `json:"last_commit"`
		} `json:"object_attributes"`
	}
	if name != "Push Hook" && name != "Merge Request Hook" {
		return Event{}, nil
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Event{}, err
	}
	if name == "Push Hook" {
		return push(in.Project.ID, in.Ref, in.After), nil
	}
	merge := in.Merge
	event := Event{Repository: in.Project.ID, Number: merge.Number, Commit: merge.Commit.ID, URL: merge.URL, Fork: merge.Source != in.Project.ID || merge.Source != merge.Target}
	switch {
	case merge.Action == "open", merge.Action == "reopen", merge.Action == "update" && merge.Before != "":
		event.Kind = "open"
	case merge.Action == "close", merge.Action == "merge":
		event.Kind = "close"
	}
	return event, nil
}

// push ignores the tags and the branches that somebody deletes.
func push(repository int64, ref, after string) Event {
	branch, found := strings.CutPrefix(ref, "refs/heads/")
	if !found || branch == "" || strings.Trim(after, "0") == "" {
		return Event{}
	}
	return Event{Kind: "push", Repository: repository, Branch: branch}
}
