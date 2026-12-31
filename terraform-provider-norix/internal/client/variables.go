package client

import (
	"context"
	"maps"
)

// VariableScope says where a shared variable is. All empty: the whole organization.
type VariableScope struct {
	TeamID, ProjectID, EnvironmentID string
}

func (s VariableScope) call(ctx context.Context, c *Client, verb, plural string, body map[string]any, out any) error {
	scope, service, ids := "Organization", "TeamService", map[string]any{}
	switch {
	case s.TeamID != "":
		scope, ids = "Team", map[string]any{"teamId": s.TeamID}
	case s.EnvironmentID != "":
		scope, service, ids = "Environment", "ProjectService", map[string]any{"projectId": s.ProjectID, "environmentId": s.EnvironmentID}
	case s.ProjectID != "":
		scope, service, ids = "Project", "ProjectService", map[string]any{"projectId": s.ProjectID}
	}
	maps.Copy(ids, body)
	return c.Call(ctx, "v1."+service+"/"+verb+scope+"SharedVariable"+plural, ids, out)
}

type SharedVariable struct {
	Key    string `json:"key"`
	Value  string `json:"value"` // Hidden when it is a secret.
	Secret bool   `json:"isSecret"`
}

func (c *Client) FindSharedVariable(ctx context.Context, scope VariableScope, key string) (SharedVariable, bool, error) {
	var resp struct {
		Entries []SharedVariable `json:"entries"`
	}
	if err := scope.call(ctx, c, "List", "s", nil, &resp); err != nil {
		return SharedVariable{}, false, err
	}
	for _, entry := range resp.Entries {
		if entry.Key == key {
			return entry, true, nil
		}
	}
	return SharedVariable{}, false, nil
}

func (c *Client) SaveSharedVariable(ctx context.Context, scope VariableScope, v SharedVariable) error {
	return scope.call(ctx, c, "Upsert", "", map[string]any{"key": v.Key, "value": v.Value, "isSecret": v.Secret}, nil)
}

func (c *Client) DeleteSharedVariable(ctx context.Context, scope VariableScope, key string) error {
	return scope.call(ctx, c, "Delete", "", map[string]any{"key": key}, nil)
}
