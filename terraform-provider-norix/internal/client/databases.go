package client

import (
	"context"
	"fmt"
	"slices"
	"time"
)

type Database struct {
	ID             string `json:"id"`
	ProjectID      string `json:"projectId"`
	EnvironmentID  string `json:"environmentId"`
	Engine         string `json:"engine"` // MANAGED_DATABASE_ENGINE_POSTGRES
	Name           string `json:"name"`
	Status         string `json:"status"`
	NodeID         string `json:"nodeId"`
	BackupSchedule string `json:"backupSchedule"`
	BackupKeep     int32  `json:"backupKeep"`
	LastError      string `json:"lastError"`
	MemoryLimitMB  int64  `json:"memoryLimitMb,string"` // 0: without a limit
}

func (c *Client) databaseCall(ctx context.Context, method string, body map[string]any) (Database, error) {
	var resp struct {
		Database Database `json:"database"`
	}
	err := c.Call(ctx, "v1.DatabaseService/"+method, body, &resp)
	return resp.Database, err
}

func (c *Client) CreateDatabase(ctx context.Context, d Database) (Database, error) {
	return c.databaseCall(ctx, "CreateManagedDatabase", map[string]any{
		"projectId": d.ProjectID, "environmentId": d.EnvironmentID, "engine": d.Engine,
		"name": d.Name, "backupSchedule": d.BackupSchedule, "memoryLimitMb": d.MemoryLimitMB,
	})
}

func (c *Client) SetDatabaseBackups(ctx context.Context, id, schedule string, keep int32) (Database, error) {
	return c.databaseCall(ctx, "SetManagedDatabaseBackups", map[string]any{"id": id, "schedule": schedule, "keep": keep})
}

// SetDatabaseMemory does not stop the database. 0: without a limit.
func (c *Client) SetDatabaseMemory(ctx context.Context, id string, mb int64) (Database, error) {
	return c.databaseCall(ctx, "SetManagedDatabaseMemory", map[string]any{"id": id, "memoryLimitMb": mb})
}

func (c *Client) FindDatabase(ctx context.Context, projectID, id string) (Database, bool, error) {
	var resp struct {
		Databases []Database `json:"databases"`
	}
	if err := c.Call(ctx, "v1.DatabaseService/ListManagedDatabases", map[string]any{"projectId": projectID}, &resp); err != nil {
		return Database{}, false, err
	}
	i := slices.IndexFunc(resp.Databases, func(d Database) bool { return d.ID == id })
	if i < 0 {
		return Database{}, false, nil
	}
	return resp.Databases[i], true, nil
}

// WaitDatabase blocks until the database runs.
func (c *Client) WaitDatabase(ctx context.Context, projectID, id string, every time.Duration) (Database, error) {
	for {
		d, found, err := c.FindDatabase(ctx, projectID, id)
		if err != nil {
			return d, err
		}
		if !found {
			return d, fmt.Errorf("the database was deleted while it started")
		}
		switch d.Status {
		case "ready":
			return d, nil
		case "failed":
			return d, fmt.Errorf("database %q does not start: %s", d.Name, d.LastError)
		}
		if err := pause(ctx, every); err != nil {
			return d, fmt.Errorf("database %q is still %s: %s: %w", d.Name, d.Status, d.LastError, err)
		}
	}
}

// DatabaseURI has the password. The server writes in its audit log who reads it.
func (c *Client) DatabaseURI(ctx context.Context, id string) (string, error) {
	var resp struct {
		URI string `json:"connectionUri"`
	}
	err := c.Call(ctx, "v1.DatabaseService/RevealManagedDatabaseUri", map[string]any{"id": id}, &resp)
	return resp.URI, err
}

// DeleteDatabase waits until the node confirms: a project cannot be deleted before.
func (c *Client) DeleteDatabase(ctx context.Context, projectID, id string, every time.Duration) error {
	if _, err := c.databaseCall(ctx, "DeleteManagedDatabase", map[string]any{"id": id}); err != nil {
		return err
	}
	for {
		d, found, err := c.FindDatabase(ctx, projectID, id)
		if err != nil || !found {
			return err
		}
		if err := pause(ctx, every); err != nil {
			return fmt.Errorf("the node of database %q has not confirmed that it is gone: %w", d.Name, err)
		}
	}
}
