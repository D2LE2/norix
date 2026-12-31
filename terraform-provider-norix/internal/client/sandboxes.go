package client

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// SandboxTemplate is one version of a template. The isolation, the variables and the internet of its build are only
// in the request.
type SandboxTemplate struct {
	ID           string            `json:"id,omitempty"`
	ProjectID    string            `json:"projectId"`
	Name         string            `json:"name"`
	Version      int64             `json:"version,omitempty"`
	State        string            `json:"state,omitempty"`
	Message      string            `json:"message,omitempty"`
	Base         string            `json:"base,omitempty"`
	Steps        []string          `json:"steps,omitempty"`
	StartCommand string            `json:"startCommand,omitempty"`
	ReadyCommand string            `json:"readyCommand,omitempty"`
	Isolation    string            `json:"isolation,omitempty"`
	Tier         string            `json:"tier,omitempty"`
	CPU          int64             `json:"cpu,omitempty"`
	MemoryMB     int64             `json:"memoryMb,omitempty"`
	DiskMB       int64             `json:"diskMb,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	EgressMode   string            `json:"egressMode,omitempty"`
	EgressAllow  []string          `json:"egressAllow,omitempty"`
	Outside      bool              `json:"outside,omitempty"`
	Log          string            `json:"log,omitempty"`
}

func (c *Client) ListSandboxTemplates(ctx context.Context, projectID string) ([]SandboxTemplate, error) {
	var resp struct {
		Templates []SandboxTemplate `json:"templates"`
	}
	err := c.Call(ctx, "v1.SandboxService/ListSandboxTemplates", map[string]any{"projectId": projectID}, &resp)
	return resp.Templates, err
}

// BuildSandboxTemplate waits until the build ends. What it returns has an id as soon as the build started.
func (c *Client) BuildSandboxTemplate(ctx context.Context, asked SandboxTemplate) (SandboxTemplate, error) {
	var resp struct {
		Template SandboxTemplate `json:"template"`
	}
	if err := c.Call(ctx, "v1.SandboxService/BuildSandboxTemplate", asked, &resp); err != nil {
		return SandboxTemplate{}, err
	}
	built := resp.Template
	for built.State == "building" {
		if err := pause(ctx, 2*time.Second); err != nil {
			return built, err
		}
		if err := c.Call(ctx, "v1.SandboxService/GetSandboxTemplate", map[string]any{"id": built.ID}, &resp); err != nil {
			return built, err
		}
		built = resp.Template
	}
	if built.State != "ready" {
		return built, fmt.Errorf("the build failed: %s\n%s", built.Message, strings.TrimSpace(built.Log))
	}
	return built, nil
}

func (c *Client) DeleteSandboxTemplate(ctx context.Context, projectID, name string, version int64) error {
	return c.Call(ctx, "v1.SandboxService/DeleteSandboxTemplate", map[string]any{"projectId": projectID, "name": name, "version": version}, nil)
}

type SandboxPool struct {
	ProjectID string `json:"projectId"`
	Template  string `json:"template,omitempty"`
	Isolation string `json:"isolation,omitempty"`
	CPU       int64  `json:"cpu,omitempty"`
	MemoryMB  int64  `json:"memoryMb,omitempty"`
	DiskMB    int64  `json:"diskMb,omitempty"`
	Size      int64  `json:"size"`
}

// SetSandboxPool returns it with what the template and the rules give to it. The size 0 removes it.
func (c *Client) SetSandboxPool(ctx context.Context, pool SandboxPool) (SandboxPool, error) {
	var resp struct {
		Pool SandboxPool `json:"pool"`
	}
	err := c.Call(ctx, "v1.SandboxService/SetSandboxPool", map[string]any{"pool": pool}, &resp)
	return resp.Pool, err
}

func (c *Client) ListSandboxPools(ctx context.Context, projectID string) ([]SandboxPool, error) {
	var resp struct {
		Pools []SandboxPool `json:"pools"`
	}
	err := c.Call(ctx, "v1.SandboxService/ListSandboxPools", map[string]any{"projectId": projectID}, &resp)
	return resp.Pools, err
}

// SandboxPolicy has the rules of a project, or of all of them when ProjectID is empty.
type SandboxPolicy struct {
	ProjectID   string   `json:"projectId,omitempty"`
	Isolation   string   `json:"isolation,omitempty"`
	Templates   []string `json:"templates,omitempty"`
	EgressMode  string   `json:"egressMode,omitempty"`
	EgressAllow []string `json:"egressAllow,omitempty"`
	Approvals   bool     `json:"approvals,omitempty"`
}

func (c *Client) FindSandboxPolicy(ctx context.Context, projectID string) (SandboxPolicy, bool, error) {
	var resp struct {
		Policies []SandboxPolicy `json:"policies"`
	}
	if err := c.Call(ctx, "v1.SandboxService/ListSandboxPolicies", map[string]any{}, &resp); err != nil {
		return SandboxPolicy{}, false, err
	}
	for _, policy := range resp.Policies {
		if policy.ProjectID == projectID {
			return policy, true, nil
		}
	}
	return SandboxPolicy{}, false, nil
}

// SetSandboxPolicy replaces the rules. Without any, they go away.
func (c *Client) SetSandboxPolicy(ctx context.Context, policy SandboxPolicy) (SandboxPolicy, error) {
	var resp struct {
		Policy SandboxPolicy `json:"policy"`
	}
	err := c.Call(ctx, "v1.SandboxService/SetSandboxPolicy", map[string]any{"policy": policy}, &resp)
	return resp.Policy, err
}
