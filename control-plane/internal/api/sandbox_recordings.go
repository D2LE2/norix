package api

import (
	"context"
	"regexp"
	"slices"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func recordingToProto(r db.SandboxRecording) *paasv1.SandboxRecording {
	out := &paasv1.SandboxRecording{
		Id: r.ID, ProjectId: r.ProjectID, SandboxId: r.SandboxID, SandboxName: r.SandboxName, Terminal: r.Terminal, Command: r.Command,
		StartedAt: r.StartedAt.Unix(), ExitCode: r.ExitCode, Bytes: r.Bytes, State: r.State, Cut: r.Cut,
	}
	if r.EndedAt != nil {
		out.EndedAt = r.EndedAt.Unix()
	}
	return out
}

func (service SandboxService) ListSandboxRecordings(ctx context.Context, request *paasv1.ListSandboxRecordingsRequest) (*paasv1.ListSandboxRecordingsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	limit := int(request.GetLimit())
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 100)
	all, space, err := db.ListSandboxRecordings(ctx, service.pool, identity.OrganizationID, request.GetProjectId(), request.GetSandboxId(), request.GetAfter(), limit+1)
	if err != nil {
		return nil, sandboxError("list the recordings", err)
	}
	out := &paasv1.ListSandboxRecordingsResponse{UsedBytes: space.Used, MostBytes: space.Most, KeepDays: space.Days}
	if len(all) > limit {
		all = all[:limit]
		out.Next = all[limit-1].ID
	}
	for _, one := range all {
		out.Recordings = append(out.Recordings, recordingToProto(one))
	}
	return out, nil
}

// GetSandboxRecording is for who can use the sandbox: a terminal shows more than the page does.
func (service SandboxService) GetSandboxRecording(ctx context.Context, request *paasv1.GetSandboxRecordingRequest) (*paasv1.GetSandboxRecordingResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	found, data, next, err := db.ReadSandboxRecording(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetPart())
	if err != nil {
		return nil, sandboxError("read a recording", err)
	}
	return &paasv1.GetSandboxRecordingResponse{Recording: recordingToProto(found), Data: data, NextPart: next}, nil
}

func (service SandboxService) DeleteSandboxRecording(ctx context.Context, request *paasv1.DeleteSandboxRecordingRequest) (*paasv1.DeleteSandboxRecordingResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	// Who wants to hide what a sandbox did is not who can delete it.
	if err := requirePerson(identity); err != nil {
		return nil, err
	}
	if err := requireOwner(identity); err != nil {
		return nil, err
	}
	if err := db.DeleteSandboxRecording(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity)); err != nil {
		return nil, sandboxError("delete a recording", err)
	}
	return &paasv1.DeleteSandboxRecordingResponse{}, nil
}

var recordingID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// SaveSandboxRecording is for the agent.
func (service AgentService) SaveSandboxRecording(ctx context.Context, request *paasv1.SaveSandboxRecordingRequest) (*paasv1.SaveSandboxRecordingResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	if !recordingID.MatchString(request.GetRecordingId()) || request.GetPart() < 0 || !slices.Contains([]string{"", "size", "space", "panel", "secrets"}, request.GetCut()) {
		return nil, invalidArgument("this is not a piece of a recording")
	}
	full, err := db.SaveRecordingPart(ctx, service.pool, node.OrganizationID, db.RecordingPart{
		NodeID: node.ID, SandboxID: request.GetSandboxId(), ID: request.GetRecordingId(), Part: request.GetPart(), Data: request.GetData(), Terminal: request.GetTerminal(), Command: request.GetCommand(),
		StartedAt: time.Unix(request.GetStartedAt(), 0), Ended: request.GetEnded(), ExitCode: request.GetExitCode(), Duration: time.Duration(request.GetDurationMs()) * time.Millisecond, Cut: request.GetCut(),
	})
	if err != nil {
		return nil, sandboxError("save a recording", err)
	}
	return &paasv1.SaveSandboxRecordingResponse{Full: full}, nil
}
