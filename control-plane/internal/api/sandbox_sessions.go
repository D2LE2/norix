package api

import (
	"context"
	"errors"
	"sync"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// Sandboxes that work together (#488).

// sessionAddress is how the others of its session find it.
func sessionAddress(name string) string {
	if name == "" {
		return ""
	}
	return name + ".session"
}

func sessionToProto(s db.SandboxSession) *paasv1.SandboxSession {
	out := &paasv1.SandboxSession{
		Id: s.ID, ProjectId: s.ProjectID, Name: s.Name, MaxSandboxes: s.MaxSandboxes, MaxCpu: s.MaxCPU, MaxMemoryMb: s.MaxMemoryMB,
		CreatedAt: s.CreatedAt.Unix(), ExpiresAt: s.ExpiresAt.Unix(),
	}
	for _, m := range s.Members {
		out.Sandboxes = append(out.Sandboxes, &paasv1.SandboxSessionMember{Id: m.ID, Name: m.Name, Address: sessionAddress(m.SessionName), State: sandboxState(m.State), NodeName: m.NodeName})
	}
	return out
}

func (service SandboxService) CreateSandboxSession(ctx context.Context, request *paasv1.CreateSandboxSessionRequest) (*paasv1.CreateSandboxSessionResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	made, err := db.CreateSandboxSession(ctx, service.pool, identity.OrganizationID, db.SandboxSession{
		ProjectID: request.GetProjectId(), Name: request.GetName(), MaxSandboxes: request.GetMaxSandboxes(), MaxCPU: request.GetMaxCpu(), MaxMemoryMB: request.GetMaxMemoryMb(),
	}, request.GetTtlSeconds(), actorOf(identity))
	if err != nil {
		return nil, sandboxError("create a session", err)
	}
	return &paasv1.CreateSandboxSessionResponse{Session: sessionToProto(made)}, nil
}

func (service SandboxService) ListSandboxSessions(ctx context.Context, request *paasv1.ListSandboxSessionsRequest) (*paasv1.ListSandboxSessionsResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	all, err := db.ListSandboxSessions(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the sessions", err)
	}
	out := &paasv1.ListSandboxSessionsResponse{}
	for _, one := range all {
		out.Sessions = append(out.Sessions, sessionToProto(one))
	}
	return out, nil
}

func (service SandboxService) ExtendSandboxSession(ctx context.Context, request *paasv1.ExtendSandboxSessionRequest) (*paasv1.ExtendSandboxSessionResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	found, err := db.ExtendSandboxSession(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetTtlSeconds())
	if err != nil {
		return nil, sandboxError("extend a session", err)
	}
	if len(found.Members) > 0 {
		if item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, found.Members[0].ID); err == nil {
			tellSandboxNode(ctx, service.pool, identity.OrganizationID, item.NodeID)
		}
	}
	return &paasv1.ExtendSandboxSessionResponse{Session: sessionToProto(found)}, nil
}

// endSession ends a session and all that it had.
func (service SandboxService) endSession(ctx context.Context, org, id string, actor db.AuditActor) error {
	found, err := db.EndSandboxSession(ctx, service.pool, org, id, actor)
	if err != nil {
		return err
	}
	problems := make([]error, len(found.Members))
	var all sync.WaitGroup
	for i, member := range found.Members {
		all.Go(func() { problems[i] = service.destroy(context.WithoutCancel(ctx), org, member.ID) })
	}
	all.Wait()
	return errors.Join(problems...)
}

func (service SandboxService) DeleteSandboxSession(ctx context.Context, request *paasv1.DeleteSandboxSessionRequest) (*paasv1.DeleteSandboxSessionResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	if err := service.endSession(ctx, identity.OrganizationID, request.GetId(), actorOf(identity)); err != nil {
		return nil, sandboxError("end a session", err)
	}
	return &paasv1.DeleteSandboxSessionResponse{}, nil
}
