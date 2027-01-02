package api

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

func logDrainError(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrLogDrainNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, db.ErrLogDrain):
		return invalidArgument(err.Error())
	default:
		return internalError(operation, err)
	}
}

// logDrainToProto leaves out the address, the values of the headers and the key of the signature.
func logDrainToProto(d db.LogDrain) *paasv1.LogDrain {
	out := &paasv1.LogDrain{
		Id: d.ID, Name: d.Name, ProjectId: d.ProjectID, WorkloadId: d.WorkloadID, Kind: d.Kind, Target: d.Target,
		Logs: d.Logs, Metrics: d.Metrics, Traces: d.Traces, Sandboxes: d.Sandboxes, SandboxTraces: d.SandboxTraces, Enabled: d.Enabled,
		HeaderNames: slices.Sorted(maps.Keys(d.Config.Headers)),
	}
	for _, n := range d.Nodes {
		node := &paasv1.LogDrainNode{
			NodeId: n.NodeID, NodeName: n.NodeName, Sent: n.Sent, Dropped: n.Dropped, Failed: n.Failed,
			WaitingBytes: n.WaitingBytes, LastError: n.LastError, ReportedAt: n.ReportedAt.Unix(),
		}
		if n.LastSentAt != nil {
			node.LastSentAt = n.LastSentAt.Unix()
		}
		out.Nodes = append(out.Nodes, node)
	}
	return out
}

func (service MetricsService) ListLogDrains(ctx context.Context, request *paasv1.ListLogDrainsRequest) (*paasv1.ListLogDrainsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	drains, err := db.ListLogDrains(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, logDrainError("list the log drains", err)
	}
	out := &paasv1.ListLogDrainsResponse{}
	for _, drain := range drains {
		out.Drains = append(out.Drains, logDrainToProto(drain))
	}
	return out, nil
}

func (service MetricsService) SaveLogDrain(ctx context.Context, request *paasv1.SaveLogDrainRequest) (*paasv1.SaveLogDrainResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	in := request.GetDrain()
	drain, secret, err := db.SaveLogDrain(ctx, service.pool, identity.OrganizationID, db.LogDrain{
		ID: in.GetId(), Name: in.GetName(), ProjectID: in.GetProjectId(), WorkloadID: in.GetWorkloadId(), Kind: in.GetKind(),
		Logs: in.GetLogs(), Metrics: in.GetMetrics(), Traces: in.GetTraces(), Sandboxes: in.GetSandboxes(), SandboxTraces: in.GetSandboxTraces(), Enabled: in.GetEnabled(),
		Config: db.LogDrainConfig{Address: request.GetAddress(), Headers: request.GetHeaders()},
	}, request.GetNewSigningSecret(), actorOf(identity))
	if err != nil {
		return nil, logDrainError("save the log drain", err)
	}
	return &paasv1.SaveLogDrainResponse{Drain: logDrainToProto(drain), SigningSecret: secret}, nil
}

func (service MetricsService) DeleteLogDrain(ctx context.Context, request *paasv1.DeleteLogDrainRequest) (*paasv1.DeleteLogDrainResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.DeleteLogDrain(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity)); err != nil {
		return nil, logDrainError("delete the log drain", err)
	}
	return &paasv1.DeleteLogDrainResponse{}, nil
}

func (service AgentService) LogDrainPlan(ctx context.Context, _ *paasv1.LogDrainPlanRequest) (*paasv1.LogDrainPlanResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	drains, apps, err := db.LogDrainsOfNode(ctx, service.pool, node.OrganizationID, node.ID)
	if err != nil {
		return nil, internalError("plan of the log drains", err)
	}
	out := &paasv1.LogDrainPlanResponse{Allow: gitssrf.PolicyFromEnv().Allowlist, OrganizationId: node.OrganizationID, NodeName: node.Name}
	for _, d := range drains {
		out.Drains = append(out.Drains, &paasv1.DesiredLogDrain{
			Id: d.ID, Kind: d.Kind, Address: d.Config.Address, Headers: d.Config.Headers, SigningSecret: d.Config.SigningSecret,
			ProjectId: d.ProjectID, WorkloadId: d.WorkloadID, Logs: d.Logs, Metrics: d.Metrics, Sandboxes: d.Sandboxes, SandboxTraces: d.SandboxTraces,
		})
	}
	for _, a := range apps {
		out.Apps = append(out.Apps, &paasv1.LogDrainApp{
			Id: a.ID, Name: a.Name, ProjectId: a.ProjectID, ProjectName: a.ProjectName, EnvironmentName: a.EnvironmentName, Sandbox: a.Sandbox,
		})
	}
	return out, nil
}

func (service AgentService) ReportLogDrains(ctx context.Context, request *paasv1.ReportLogDrainsRequest) (*paasv1.ReportLogDrainsResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	reports := map[string]db.LogDrainNode{}
	for _, d := range request.GetDrains() {
		report := db.LogDrainNode{Sent: d.GetSent(), Dropped: d.GetDropped(), Failed: d.GetFailed(), WaitingBytes: d.GetWaitingBytes(), LastError: d.GetLastError()}
		if at := d.GetLastSentAt(); at > 0 {
			moment := time.Unix(at, 0)
			report.LastSentAt = &moment
		}
		reports[d.GetId()] = report
	}
	if err := db.ReportLogDrains(ctx, service.pool, node.OrganizationID, node.ID, reports); err != nil {
		return nil, internalError("report of the log drains", err)
	}
	return &paasv1.ReportLogDrainsResponse{}, nil
}
