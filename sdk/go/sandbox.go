package norix

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Sandboxes: run code apart from the rest, for a while. docs/user/sandboxes.md

// Reasons are the ones of v1.SandboxErrorReason, in their order.
var Reasons = []string{"", "INVALID", "NOT_FOUND", "QUOTA", "NO_NODE", "ISOLATION", "NODE_OFFLINE", "NOT_RUNNING", "FILE", "UNSUPPORTED", "START", "POLICY"}

// Error is what the panel answered. Code is of Connect, such as "not_found"; Reason is only of the sandboxes.
type Error struct{ Message, Code, Reason string }

func (e *Error) Error() string { return e.Message }

type answerError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details []struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"details"`
}

func (a answerError) err() error {
	out := &Error{Message: a.Message, Code: a.Code}
	if out.Message == "" {
		out.Message = "the panel gave no reason"
	}
	for _, detail := range a.Details {
		if detail.Type == "v1.SandboxError" {
			// A message with one number: its field and the number.
			value, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(detail.Value, "="))
			if err == nil && len(value) == 2 && int(value[1]) < len(Reasons) {
				out.Reason = Reasons[value[1]]
			}
		}
	}
	return out
}

// SandboxOptions are what a sandbox can have. Without a size or an isolation: the ones of its template or its copy.
type SandboxOptions struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	// blank, python, node, go, or a template of yours: its name, or name@version.
	Template           string              `json:"template,omitempty"`
	SnapshotID         string              `json:"snapshotId,omitempty"`
	TTLSeconds         int                 `json:"ttlSeconds,omitempty"`
	IdleTimeoutSeconds int                 `json:"idleTimeoutSeconds,omitempty"`
	IdleAction         string              `json:"idleAction,omitempty"` // stop or pause.
	CPU                int                 `json:"cpu,omitempty"`
	MemoryMB           int                 `json:"memoryMb,omitempty"`
	DiskMB             int                 `json:"diskMb,omitempty"`
	Isolation          string              `json:"isolation,omitempty"`
	EgressMode         string              `json:"egressMode,omitempty"`
	EgressAllow        []string            `json:"egressAllow,omitempty"`
	Env                map[string]string   `json:"env,omitempty"`
	Secrets            map[string]string   `json:"secrets,omitempty"`
	Credentials        []SandboxCredential `json:"credentials,omitempty"`
	Volumes            []SandboxMount      `json:"volumes,omitempty"`
	IdentityAudience   string              `json:"identityAudience,omitempty"`
	// ModelID is one of ListSandboxModels. Its key never enters the sandbox.
	ModelID string `json:"modelId,omitempty"`
	// Record saves what its commands and its terminals write, without its secrets.
	Record bool `json:"record,omitempty"`
	// SessionID is one of CreateSandboxSession: the others of the session find it as <name>.session.
	SessionID string `json:"sessionId,omitempty"`
	// Git is a repository to start with.
	Git *GitSource `json:"git,omitempty"`
}

// SandboxMount is a volume, by its name or its id, in a folder.
type SandboxMount struct {
	Volume string `json:"volume"`
	Path   string `json:"path"`
}

// SandboxCredential is a key that the node adds to the calls to http://<host>.norix:4180. The sandbox never has it.
type SandboxCredential struct {
	Host   string   `json:"host"`
	Header string   `json:"header,omitempty"`
	Value  string   `json:"value,omitempty"`
	Allow  []string `json:"allow,omitempty"`
}

// Sandbox is one of them. State is running, stopped, paused, failed…
type Sandbox struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Tier     string `json:"tier"`
	NodeName string `json:"nodeName"`

	client *Client
}

// Result is how a command ended. 124 with TimedOut: it reached its limit of time.
type Result struct {
	ExitCode       int
	TimedOut       bool
	Stdout, Stderr []byte
}

// RunOptions are for a command. Without a limit of time, it runs until it ends.
type RunOptions struct {
	Env     map[string]string
	Cwd     string
	Stdin   []byte
	Timeout time.Duration
	// The output while it comes, and then it is not in the Result.
	Stdout, Stderr io.Writer
}

// SandboxAPI calls any method of docs/reference/sandbox-api.md: SandboxAPI(ctx, "ListSandboxUsage", in, &out).
func (c *Client) SandboxAPI(ctx context.Context, method string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	answer, err := c.send(ctx, http.MethodPost, "/api/v1.SandboxService/"+method, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer answer.Close()
	if out == nil {
		out = &struct{}{}
	}
	return json.NewDecoder(answer).Decode(out)
}

// NewSandbox creates one and waits until it runs.
func (c *Client) NewSandbox(ctx context.Context, options SandboxOptions) (*Sandbox, error) {
	if options.Name == "" {
		random := make([]byte, 5)
		_, _ = rand.Read(random)
		options.Name = "sdk-" + hex.EncodeToString(random)
	}
	return c.one(ctx, "CreateSandbox", options)
}

func (c *Client) GetSandbox(ctx context.Context, id string) (*Sandbox, error) {
	return c.one(ctx, "GetSandbox", map[string]any{"id": id})
}

func (c *Client) one(ctx context.Context, method string, in any) (*Sandbox, error) {
	var out struct{ Sandbox *Sandbox }
	if err := c.SandboxAPI(ctx, method, in, &out); err != nil {
		return nil, err
	}
	if out.Sandbox == nil {
		return nil, errors.New("the panel did not answer with a sandbox")
	}
	return c.own(out.Sandbox), nil
}

func (c *Client) own(box *Sandbox) *Sandbox {
	box.client = c
	box.State = strings.ToLower(strings.TrimPrefix(box.State, "SANDBOX_STATE_"))
	return box
}

func (s *Sandbox) change(ctx context.Context, method string, more map[string]any) error {
	in := map[string]any{"id": s.ID}
	for name, value := range more {
		in[name] = value
	}
	now, err := s.client.one(ctx, method, in)
	if err == nil {
		*s = *now
	}
	return err
}

func (s *Sandbox) Refresh(ctx context.Context) error { return s.change(ctx, "GetSandbox", nil) }

// Stop ends its programs, and its files stay.
func (s *Sandbox) Stop(ctx context.Context) error  { return s.change(ctx, "StopSandbox", nil) }
func (s *Sandbox) Start(ctx context.Context) error { return s.change(ctx, "StartSandbox", nil) }

// Pause stops its programs where they are, without memory. Only in a micro-VM.
func (s *Sandbox) Pause(ctx context.Context) error  { return s.change(ctx, "PauseSandbox", nil) }
func (s *Sandbox) Resume(ctx context.Context) error { return s.change(ctx, "StartSandbox", nil) }

// Extend moves its end to that time from now.
func (s *Sandbox) Extend(ctx context.Context, ttl time.Duration) error {
	return s.change(ctx, "ExtendSandbox", map[string]any{"ttlSeconds": int(ttl.Seconds())})
}

// SetEgress says what it can reach: names and addresses, or everything with the mode "open".
func (s *Sandbox) SetEgress(ctx context.Context, mode string, allow ...string) error {
	return s.change(ctx, "SetSandboxEgress", map[string]any{"egressMode": mode, "egressAllow": allow})
}

// SetCredentials changes all of them: the ones that are not here go away.
func (s *Sandbox) SetCredentials(ctx context.Context, credentials ...SandboxCredential) error {
	return s.change(ctx, "SetSandboxCredentials", map[string]any{"credentials": credentials})
}

func (s *Sandbox) Destroy(ctx context.Context) error {
	return s.client.SandboxAPI(ctx, "DestroySandbox", map[string]any{"id": s.ID}, nil)
}

// Fork makes others that go on from here: all of them, or none. Outside of a micro-VM it needs filesOnly.
func (s *Sandbox) Fork(ctx context.Context, count int, filesOnly bool) ([]*Sandbox, error) {
	var out struct{ Sandboxes []*Sandbox }
	err := s.client.SandboxAPI(ctx, "ForkSandbox", map[string]any{"id": s.ID, "count": count, "filesOnly": filesOnly}, &out)
	for _, box := range out.Sandboxes {
		s.client.own(box)
	}
	return out.Sandboxes, err
}

// Snapshot makes a copy, and returns its id for SandboxOptions.SnapshotID. With memory, its programs too.
func (s *Sandbox) Snapshot(ctx context.Context, name string, memory bool) (id string, err error) {
	var out struct{ SnapshotID string }
	err = s.client.SandboxAPI(ctx, "SnapshotSandbox", map[string]any{"id": s.ID, "name": name, "memory": memory}, &out)
	return out.SnapshotID, err
}

// GitSource is "owner/name" of an account of Repositories, or the address of a public repository.
type GitSource struct {
	Repository string `json:"repository"`
	Ref        string `json:"ref,omitempty"`
}

// Diff is what changed in that repository, for "git apply".
func (s *Sandbox) Diff(ctx context.Context) ([]byte, error) {
	var out struct{ Patch []byte }
	err := s.client.SandboxAPI(ctx, "GetSandboxDiff", map[string]any{"id": s.ID}, &out)
	return out.Patch, err
}

// OpenPullRequest proposes the changes in a new branch, and returns its address. Look at Diff before.
func (s *Sandbox) OpenPullRequest(ctx context.Context, title, description string) (address string, err error) {
	var out struct{ URL string }
	err = s.client.SandboxAPI(ctx, "OpenSandboxPullRequest", map[string]any{"id": s.ID, "title": title, "description": description}, &out)
	return out.URL, err
}

// CodeResult is what a piece of code did.
type CodeResult struct {
	Stdout, Stderr string
	// Outputs has what it showed, and at the end the value of the last line.
	Outputs []struct {
		Data   map[string]string // By its type: text/plain, image/png in base64...
		Result bool
	}
	Error *struct{ Name, Value, Traceback string }
	End   struct{ TimedOut, Lost, Cut bool }
}

// RunCode runs python or javascript that keeps its variables for the next time. An error of the code is in the result.
func (s *Sandbox) RunCode(ctx context.Context, language, code string) (result CodeResult, err error) {
	err = s.client.SandboxAPI(ctx, "RunSandboxCode", map[string]any{"id": s.ID, "language": language, "code": code}, &result)
	return result, err
}

// Checkpoint is a point where a sandbox can go back to.
type Checkpoint struct {
	ID, ParentID, Label, State string
	Metadata                   map[string]string
	Memory, Current            bool
}

// Checkpoint saves the sandbox as it is, to go back to it with Restore. With keep, the oldest ones are deleted until
// that many are left.
func (s *Sandbox) Checkpoint(ctx context.Context, label string, keep int) (Checkpoint, error) {
	var out struct{ Checkpoint Checkpoint }
	err := s.client.SandboxAPI(ctx, "CreateSandboxCheckpoint", map[string]any{"id": s.ID, "label": label, "keep": keep}, &out)
	return out.Checkpoint, err
}

// Checkpoints has the oldest first.
func (s *Sandbox) Checkpoints(ctx context.Context) ([]Checkpoint, error) {
	var out struct{ Checkpoints []Checkpoint }
	err := s.client.SandboxAPI(ctx, "ListSandboxCheckpoints", map[string]any{"id": s.ID}, &out)
	return out.Checkpoints, err
}

// Restore goes back to a checkpoint, or to the last one when id is empty. What the sandbox has now is lost.
func (s *Sandbox) Restore(ctx context.Context, id string) error {
	return s.client.SandboxAPI(ctx, "RestoreSandboxCheckpoint", map[string]any{"id": s.ID, "checkpointId": id}, nil)
}

// Expose gives an address to a port. access is token, public or private; the token is empty for the others.
func (s *Sandbox) Expose(ctx context.Context, port int, access string) (address, token string, err error) {
	var out struct{ Port struct{ URL, Token string } }
	err = s.client.SandboxAPI(ctx, "ExposeSandboxPort", map[string]any{"id": s.ID, "port": port, "access": access}, &out)
	return out.Port.URL, out.Port.Token, err
}

// Run runs a program with its arguments and waits. For the shell: Run(ctx, options, "sh", "-c", script).
func (s *Sandbox) Run(ctx context.Context, options RunOptions, command ...string) (result Result, err error) {
	body, err := json.Marshal(map[string]any{
		"id": s.ID, "command": command, "env": options.Env, "cwd": options.Cwd, "stdin": options.Stdin, "timeoutSeconds": int(options.Timeout.Seconds()),
	})
	if err != nil {
		return result, err
	}
	var out, errs bytes.Buffer
	if options.Stdout == nil {
		options.Stdout = &out
	}
	if options.Stderr == nil {
		options.Stderr = &errs
	}
	frame := append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(body))), body...)
	answer, err := s.client.send(ctx, http.MethodPost, "/api/v1.SandboxService/StreamExecSandbox", "application/connect+json", bytes.NewReader(frame))
	if err != nil {
		return result, err
	}
	defer answer.Close()
	for ended := false; ; {
		var head [5]byte
		if _, err := io.ReadFull(answer, head[:]); err != nil {
			return result, fmt.Errorf("the panel closed the connection before the command ended: %w", err)
		}
		message, err := io.ReadAll(io.LimitReader(answer, int64(binary.BigEndian.Uint32(head[1:]))))
		if err != nil {
			return result, err
		}
		var event struct {
			Stdout, Stderr []byte
			Exit           *struct {
				Code     int
				TimedOut bool
			}
			Error *answerError
		}
		if err := json.Unmarshal(message, &event); err != nil {
			return result, err
		}
		switch {
		case event.Error != nil:
			return result, event.Error.err()
		case head[0]&2 != 0:
			result.Stdout, result.Stderr = out.Bytes(), errs.Bytes()
			if !ended {
				err = errors.New("the command has no exit code")
			}
			return result, err
		case event.Exit != nil:
			ended, result.ExitCode, result.TimedOut = true, event.Exit.Code, event.Exit.TimedOut
		}
		if _, err := options.Stdout.Write(event.Stdout); err != nil {
			return result, err
		}
		if _, err := options.Stderr.Write(event.Stderr); err != nil {
			return result, err
		}
	}
}

func (s *Sandbox) file(path string) string {
	return "/api/sandboxes/" + s.ID + "/files?path=" + url.QueryEscape(path)
}

// WriteFile writes a complete file, of any size.
func (s *Sandbox) WriteFile(ctx context.Context, path string, content io.Reader) error {
	answer, err := s.client.send(ctx, http.MethodPut, s.file(path), "application/octet-stream", content)
	if err != nil {
		return err
	}
	return answer.Close()
}

// ReadFile gives the content of a file. The caller closes it.
func (s *Sandbox) ReadFile(ctx context.Context, path string) (io.ReadCloser, error) {
	return s.client.send(ctx, http.MethodGet, s.file(path), "", nil)
}

// send has no limit of time besides the one of ctx: a command can be silent for hours.
func (c *Client) send(ctx context.Context, method, path, kind string, body io.Reader) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Connect-Protocol-Version", "1")
	if kind != "" {
		request.Header.Set("Content-Type", kind)
	}
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := *c.HTTPClient
	client.Timeout = 0
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 300 {
		return response.Body, nil
	}
	defer response.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	var answer answerError
	if json.Unmarshal(text, &answer) != nil || answer.Message == "" {
		// It is from a proxy, and not from the panel.
		answer = answerError{Message: fmt.Sprintf("%s %s: HTTP %d %.200s", method, path, response.StatusCode, text)}
	}
	return nil, answer.err()
}
