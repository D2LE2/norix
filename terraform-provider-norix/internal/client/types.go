package client

import (
	"context"
	"fmt"
	"time"
)

// JSON uses proto3 JSON names (camelCase), matching Connect JSON.

type Project struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId"`
	Name           string `json:"name"`
}

type Workload struct {
	ID             string            `json:"id"`
	ProjectID      string            `json:"projectId"`
	Name           string            `json:"name"`
	ImageOrSource  string            `json:"imageOrSource"`
	SourceKind     string            `json:"sourceKind"`
	GitURL         string            `json:"gitUrl"`
	GitRef         string            `json:"gitRef"`
	DockerfilePath string            `json:"dockerfilePath"`
	EnvVars        map[string]string `json:"envVars"`
	CPUShares      int32             `json:"cpuShares"`
	// Protobuf JSON writes int64 as a string.
	MemoryLimitMB int64  `json:"memoryLimitMb,string"`
	ContainerPort int32  `json:"containerPort"`
	ReplicaCount  int32  `json:"replicaCount"`
	Status        string `json:"status"`
	Endpoint      string `json:"endpoint"`
	LastError     string `json:"lastError,omitempty"`

	DesiredGeneration  int64 `json:"desiredGeneration,string,omitempty"`
	ObservedGeneration int64 `json:"observedGeneration,string,omitempty"`

	Idle struct {
		Seconds int32 `json:"seconds"`
	} `json:"idle,omitzero"` // Only in ListWorkloads.
}

type DomainRoute struct {
	ID         string `json:"id"`
	WorkloadID string `json:"workloadId"`
	Hostname   string `json:"hostname"`
	Status     string `json:"status"`
	TLSMode    string `json:"tlsMode"`
	HTTPSURL   string `json:"httpsUrl"`
}

type Node struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Status   string            `json:"status"`
	Role     string            `json:"role"`
	Zone     string            `json:"zone"`
	Labels   map[string]string `json:"labels"`
	Cordoned bool              `json:"cordoned"`
}

func (c *Client) CreateProject(ctx context.Context, name string) (Project, error) {
	var resp struct {
		Project Project `json:"project"`
	}
	if err := c.Call(ctx, "v1.ProjectService/CreateProject", map[string]any{"name": name}, &resp); err != nil {
		return Project{}, err
	}
	return resp.Project, nil
}

func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var resp struct {
		Projects []Project `json:"projects"`
	}
	if err := c.Call(ctx, "v1.ProjectService/ListProjects", map[string]any{}, &resp); err != nil {
		return nil, err
	}
	return resp.Projects, nil
}

func (c *Client) DeleteProject(ctx context.Context, id string) error {
	return c.Call(ctx, "v1.ProjectService/DeleteProject", map[string]any{"id": id}, nil)
}

func (c *Client) CreateWorkload(ctx context.Context, w Workload) (Workload, error) {
	var resp struct {
		Workload Workload `json:"workload"`
	}
	if err := c.Call(ctx, "v1.WorkloadService/CreateWorkload", map[string]any{"workload": w}, &resp); err != nil {
		return Workload{}, err
	}
	return resp.Workload, nil
}

// UpdateWorkload changes only the settings that the provider has. The API replaces the whole
// workload, so the others, such as volumes and health checks, are sent back as they are.
func (c *Client) UpdateWorkload(ctx context.Context, w Workload) (Workload, error) {
	var list struct {
		Workloads []map[string]any `json:"workloads"`
	}
	if err := c.Call(ctx, "v1.WorkloadService/ListWorkloads", map[string]any{"projectId": w.ProjectID}, &list); err != nil {
		return Workload{}, err
	}
	var body map[string]any
	for _, item := range list.Workloads {
		if item["id"] == w.ID {
			body = item
		}
	}
	if body == nil {
		return Workload{}, fmt.Errorf("workload %s not found", w.ID)
	}
	for key, value := range map[string]any{
		"name": w.Name, "sourceKind": w.SourceKind, "gitUrl": w.GitURL, "gitRef": w.GitRef,
		"dockerfilePath": w.DockerfilePath, "cpuShares": w.CPUShares, "memoryLimitMb": fmt.Sprint(w.MemoryLimitMB),
		"containerPort": w.ContainerPort, "replicaCount": w.ReplicaCount,
	} {
		body[key] = value
	}
	if w.SourceKind != "git" { // The image of a Git workload is the one of its last build.
		body["imageOrSource"] = w.ImageOrSource
	}
	if w.EnvVars != nil {
		body["envVars"] = w.EnvVars
	}
	var resp struct {
		Workload Workload `json:"workload"`
	}
	if err := c.Call(ctx, "v1.WorkloadService/UpdateWorkload", map[string]any{"workload": body}, &resp); err != nil {
		return Workload{}, err
	}
	return resp.Workload, nil
}

// SetIdle changes after how long without visits the app stops. 0 is always on.
func (c *Client) SetIdle(ctx context.Context, id string, seconds int32) error {
	return c.Call(ctx, "v1.WorkloadService/SetWorkloadIdle", map[string]any{"workloadId": id, "seconds": seconds}, nil)
}

func (c *Client) ListWorkloads(ctx context.Context, projectID string) ([]Workload, error) {
	var resp struct {
		Workloads []Workload `json:"workloads"`
	}
	if err := c.Call(ctx, "v1.WorkloadService/ListWorkloads", map[string]any{"projectId": projectID}, &resp); err != nil {
		return nil, err
	}
	return resp.Workloads, nil
}

// Deploy starts the workload, or builds it first when it comes from Git, and waits until it runs.
func (c *Client) Deploy(ctx context.Context, w Workload, every time.Duration) (Workload, error) {
	if w.SourceKind == "git" {
		var build struct {
			ID string `json:"buildId"`
		}
		err := c.Call(ctx, "v1.WorkloadService/DeployFromGit", map[string]any{
			"workloadId": w.ID, "gitUrl": w.GitURL, "gitRef": w.GitRef,
			"dockerfilePath": w.DockerfilePath, "containerPort": w.ContainerPort,
		}, &build)
		if err != nil {
			return Workload{}, err
		}
		if err := c.waitBuild(ctx, w.ID, build.ID, every); err != nil {
			return Workload{}, err
		}
	} else if err := c.Call(ctx, "v1.WorkloadService/Deploy", map[string]any{
		"workload": map[string]any{"id": w.ID}, "containerPort": w.ContainerPort,
	}, nil); err != nil {
		return Workload{}, err
	}
	for {
		items, err := c.ListWorkloads(ctx, w.ProjectID)
		if err != nil {
			return Workload{}, err
		}
		current, found := FindWorkload(items, w.ID)
		if !found {
			return Workload{}, fmt.Errorf("workload %q was deleted during the deploy", w.Name)
		}
		if current.ObservedGeneration >= current.DesiredGeneration {
			switch current.Status {
			case "running":
				return current, nil
			case "failed":
				return current, fmt.Errorf("workload %q does not start: %s", current.Name, current.LastError)
			}
		}
		if err := pause(ctx, every); err != nil {
			return current, fmt.Errorf("workload %q is still %s: %s: %w", current.Name, current.Status, current.LastError, err)
		}
	}
}

func (c *Client) waitBuild(ctx context.Context, workloadID, buildID string, every time.Duration) error {
	for {
		var list struct {
			Builds []struct {
				ID        string `json:"id"`
				Status    string `json:"status"`
				LastError string `json:"lastError"`
			} `json:"builds"`
		}
		if err := c.Call(ctx, "v1.WorkloadService/ListBuilds", map[string]any{"workloadId": workloadID}, &list); err != nil {
			return err
		}
		for _, build := range list.Builds {
			if build.ID != buildID {
				continue
			}
			switch build.Status {
			case "succeeded":
				return nil
			case "failed":
				return fmt.Errorf("the build failed: %s", build.LastError)
			}
		}
		if err := pause(ctx, every); err != nil {
			return fmt.Errorf("the build has not finished: %w", err)
		}
	}
}

func pause(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

func (c *Client) DeleteWorkload(ctx context.Context, id string) error {
	return c.Call(ctx, "v1.WorkloadService/DeleteWorkload", map[string]any{"id": id}, nil)
}

// Removing is true while the server waits for the node to confirm a delete.
func (w Workload) Removing() bool {
	return w.Status == "deleting" || w.Status == "orphaned"
}

// WaitWorkloadGone blocks until the workload is no longer listed: DeleteWorkload only starts the
// delete, and a project cannot be deleted while it still has workloads.
func (c *Client) WaitWorkloadGone(ctx context.Context, projectID, id string, every time.Duration) error {
	for {
		items, err := c.ListWorkloads(ctx, projectID)
		if err != nil {
			return err
		}
		workload, found := FindWorkload(items, id)
		if !found {
			return nil
		}
		if workload.Status == "orphaned" {
			return fmt.Errorf("the node of workload %q is offline and cannot confirm that the container is gone; bring it back, or force the delete in the Norix UI", workload.Name)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("workload %q is still being deleted: %w", workload.Name, ctx.Err())
		case <-time.After(every):
		}
	}
}

func (c *Client) AssignDomain(ctx context.Context, workloadID, hostname, tlsMode string) (DomainRoute, error) {
	var resp struct {
		Route DomainRoute `json:"route"`
	}
	body := map[string]any{"workloadId": workloadID, "hostname": hostname}
	if tlsMode != "" {
		body["tlsMode"] = tlsMode
	}
	if err := c.Call(ctx, "v1.WorkloadService/AssignDomain", body, &resp); err != nil {
		return DomainRoute{}, err
	}
	return resp.Route, nil
}

func (c *Client) ListDomains(ctx context.Context, projectID string) ([]DomainRoute, error) {
	var resp struct {
		Routes []DomainRoute `json:"routes"`
	}
	if err := c.Call(ctx, "v1.WorkloadService/ListDomains", map[string]any{"projectId": projectID}, &resp); err != nil {
		return nil, err
	}
	return resp.Routes, nil
}

func (c *Client) UnassignDomain(ctx context.Context, id string) error {
	return c.Call(ctx, "v1.WorkloadService/UnassignDomain", map[string]any{"id": id}, nil)
}

func (c *Client) ListNodes(ctx context.Context) ([]Node, error) {
	var resp struct {
		Nodes []Node `json:"nodes"`
	}
	if err := c.Call(ctx, "v1.AgentService/ListNodes", map[string]any{}, &resp); err != nil {
		return nil, err
	}
	return resp.Nodes, nil
}

func (c *Client) CreateJoinToken(ctx context.Context, nodeName string, ttlSeconds int64) (token, expiresAt string, err error) {
	var resp struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expiresAt"`
	}
	body := map[string]any{"nodeName": nodeName}
	if ttlSeconds > 0 {
		body["ttlSeconds"] = ttlSeconds
	}
	if err := c.Call(ctx, "v1.AgentService/CreateJoinToken", body, &resp); err != nil {
		return "", "", err
	}
	return resp.Token, resp.ExpiresAt, nil
}

func (c *Client) UpdateNodeSchedule(ctx context.Context, nodeID, role, zone string, labels map[string]string) (Node, error) {
	var resp struct {
		Node Node `json:"node"`
	}
	body := map[string]any{"nodeId": nodeID}
	if role != "" {
		body["role"] = role
	}
	if zone != "" {
		body["zone"] = zone
	}
	if labels != nil {
		body["labels"] = labels
	}
	if err := c.Call(ctx, "v1.AgentService/UpdateNodeSchedule", body, &resp); err != nil {
		return Node{}, err
	}
	return resp.Node, nil
}

func (c *Client) CordonNode(ctx context.Context, nodeID string, cordoned bool) (Node, error) {
	var resp struct {
		Node Node `json:"node"`
	}
	err := c.Call(ctx, "v1.AgentService/CordonNode", map[string]any{"nodeId": nodeID, "cordoned": cordoned}, &resp)
	return resp.Node, err
}

func (c *Client) RevokeNodeToken(ctx context.Context, nodeID string) error {
	return c.Call(ctx, "v1.AgentService/RevokeNodeToken", map[string]any{"nodeId": nodeID}, nil)
}

func (c *Client) DeleteNode(ctx context.Context, nodeID string) error {
	return c.Call(ctx, "v1.AgentService/DeleteNode", map[string]any{"nodeId": nodeID}, nil)
}

func FindProject(items []Project, id string) (Project, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return Project{}, false
}

func FindWorkload(items []Workload, id string) (Workload, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return Workload{}, false
}

func FindDomain(items []DomainRoute, id string) (DomainRoute, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return DomainRoute{}, false
}

func FindNode(items []Node, id string) (Node, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return Node{}, false
}
