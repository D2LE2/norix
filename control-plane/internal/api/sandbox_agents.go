package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxagents"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (service SandboxService) ListSandboxAgents(ctx context.Context, _ *paasv1.ListSandboxAgentsRequest) (*paasv1.ListSandboxAgentsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	all, err := sandboxagents.All()
	if err != nil {
		// It is of a file that the administrator of the server wrote.
		return nil, failedPrecondition(err.Error())
	}
	out := &paasv1.ListSandboxAgentsResponse{}
	for _, agent := range all {
		item := &paasv1.SandboxAgent{Id: agent.ID, Name: agent.Name, Version: agent.Version, License: agent.License, Website: agent.Website, About: agent.About}
		for _, provider := range agent.Providers {
			item.Providers = append(item.Providers, &paasv1.SandboxAgentProvider{Name: provider.Name, Secret: provider.Key, EgressAllow: provider.Allow})
		}
		out.Agents = append(out.Agents, item)
	}
	return out, nil
}

// withSandboxAgent changes what somebody asked, for a coding agent: it reaches its model and what the person
// allows, and until it is installed, also where it comes from.
func withSandboxAgent(id string, asked db.Sandbox, secrets map[string]string) (db.Sandbox, error) {
	if strings.HasPrefix(asked.Template, db.SandboxAgentPrefix) {
		return asked, db.SandboxProblemf(db.SandboxInvalid, "ask for an agent with the field agent")
	}
	if id == "" {
		return asked, nil
	}
	agent, err := sandboxagents.ByID(id)
	if err != nil {
		return asked, db.SandboxProblemf(db.SandboxInvalid, "%s", err)
	}
	provider, err := agent.ProviderFor(func(key string) bool {
		if asked.ModelID != "" {
			return db.ModelVariables(asked.ModelProvider)[key] != ""
		}
		return secrets[key] != ""
	})
	if err != nil {
		return asked, db.SandboxProblemf(db.SandboxInvalid, "%s", err)
	}
	if asked.EgressMode != "" && asked.EgressMode != "restricted" {
		return asked, db.SandboxProblemf(db.SandboxInvalid, "a coding agent only reaches its model and what egress_allow has")
	}
	reach := provider.Allow
	if asked.ModelID != "" {
		reach = nil // The node asks for it.
	}
	allow := append(append([]string{}, reach...), asked.EgressAllow...)
	if allow, _, err = db.NormalizeSandboxEgress(allow); err != nil {
		return asked, err
	}
	asked.AgentAllow = &allow
	asked.EgressAllow = append(append([]string{}, allow...), agent.InstallAllow...)
	asked.Template = db.SandboxAgentPrefix + agent.ID
	if asked.MemoryMB == 0 {
		asked.MemoryMB = agent.MemoryMB
	}
	env := maps.Clone(agent.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, asked.Env)
	asked.Env = env
	return asked, nil
}

// openSandboxAgent installs the agent the first time, in view of the person, and closes what only that needed.
// Then it returns how to start it. If the installation fails or is cut, the next terminal does it again.
func openSandboxAgent(ctx context.Context, conn *websocket.Conn, pool *pgxpool.Pool, item db.Sandbox, id string) (sandboxOperation, db.Sandbox, error) {
	agent, err := sandboxagents.ByID(id)
	if err != nil {
		return sandboxOperation{}, item, db.SandboxProblemf(db.SandboxUnsupported, "%s any more. The sandbox still works: open it with a command, such as sh", err)
	}
	provider, err := agent.ProviderFor(func(key string) bool {
		if item.ModelID != "" {
			return db.ModelVariables(item.ModelProvider)[key] != ""
		}
		for _, name := range item.SecretNames {
			if name == key {
				return true
			}
		}
		return false
	})
	if item.ModelID != "" && item.ModelName == "" {
		err = errors.New("somebody disconnected the model of this sandbox from Norix. Its files are still there: open it with a command, such as sh")
	}
	if err != nil {
		return sandboxOperation{}, item, db.SandboxProblemf(db.SandboxInvalid, "%s", err)
	}
	if item.AgentAllow != nil {
		say := func(text string) error {
			return conn.Write(ctx, websocket.MessageBinary, []byte(strings.ReplaceAll(text, "\n", "\r\n")))
		}
		if err := say(fmt.Sprintf("Installing %s %s. It takes a few minutes, only the first time.\n\n", agent.Name, agent.Version)); err != nil {
			return sandboxOperation{}, item, err
		}
		outcome, err := installSandboxAgent(ctx, pool, item, agent, say)
		if err != nil {
			return sandboxOperation{}, item, err
		}
		if outcome.Code != 0 {
			return sandboxOperation{}, item, db.SandboxProblemf(db.SandboxStart, "%s could not be installed (code %d). Open the terminal again to try it again", agent.Name, outcome.Code)
		}
		if item, err = db.SandboxAgentInstalled(ctx, pool, item.OrganizationID, item.ID); err != nil {
			return sandboxOperation{}, item, err
		}
		tellSandboxNode(ctx, pool, item.OrganizationID, item.NodeID)
		if err := applySandboxEgress(ctx, pool, item, false); err != nil {
			return sandboxOperation{}, item, err
		}
	}
	return sandboxScript(`mkdir -p "$1" && cd "$1" && `+provider.Start, agent.Folder), item, nil
}

func installSandboxAgent(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, agent sandboxagents.Agent, say func(string) error) (outcome sandboxOutcome, err error) {
	operation := sandboxScript("set -e\n" + agent.Install)
	operation.TimeoutSeconds = 1800
	// It does not need the key.
	operation.Env = map[string]string{}
	for _, name := range item.SecretNames {
		operation.Env[name] = ""
	}
	stream, err := openSandbox(ctx, pool, item, operation)
	if err != nil {
		return outcome, err
	}
	defer stream.Close()
	_ = stream.End()
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			return stream.Outcome(ctx)
		}
		if err != nil {
			return outcome, sandboxStreamError(err)
		}
		if err := say(string(chunk.Data)); err != nil {
			return outcome, err
		}
	}
}
