package api

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// What happened to the sandboxes, what they reach and what they use (#406, #409, #412, #444).

func (service SandboxService) reader(ctx context.Context) (auth.SessionIdentity, error) {
	identity, ok := SessionFromContext(ctx)
	return identity, requireSession(identity, ok)
}

func (service SandboxService) ListSandboxEvents(ctx context.Context, request *paasv1.ListSandboxEventsRequest) (*paasv1.ListSandboxEventsResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	events, err := db.ListSandboxEvents(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetBefore(), request.GetLimit())
	if err != nil {
		return nil, sandboxError("list the events", err)
	}
	out := &paasv1.ListSandboxEventsResponse{Days: int32(db.SandboxHistory())}
	for _, it := range events {
		out.Events = append(out.Events, &paasv1.SandboxEvent{Id: it.ID, Kind: it.Kind, Detail: it.Detail, CreatedAt: it.CreatedAt.Unix()})
	}
	return out, nil
}

func (service SandboxService) ListSandboxDestinations(ctx context.Context, request *paasv1.ListSandboxDestinationsRequest) (*paasv1.ListSandboxDestinationsResponse, error) {
	identity, err := service.mutator(ctx) // Where the code of somebody connects is not for the whole team.
	if err != nil {
		return nil, err
	}
	reached, err := db.ListSandboxReached(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetDenied())
	if err != nil {
		return nil, sandboxError("list the destinations", err)
	}
	out := &paasv1.ListSandboxDestinationsResponse{}
	for _, it := range reached {
		out.Destinations = append(out.Destinations, &paasv1.SandboxDestination{
			To: it.To, Port: it.Port, Allowed: it.Allowed, Attempts: it.Count, SentBytes: it.Bytes, FirstAt: it.FirstAt.Unix(), LastAt: it.LastAt.Unix(),
		})
	}
	return out, nil
}

// saveCommand writes that a command ran. Only its program: a password can be in the rest.
func (service SandboxService) saveCommand(ctx context.Context, item db.Sandbox, argv []string, outcome sandboxOutcome) {
	how := fmt.Sprintf("exit %d", outcome.Code)
	if outcome.TimedOut {
		how = "it reached its limit of time"
	}
	if err := db.AddSandboxEvent(context.WithoutCancel(ctx), service.pool, item.OrganizationID, item.ID, "command", fmt.Sprintf("%.100s", path.Base(argv[0]))+": "+how); err != nil {
		slog.Warn("save a command of a sandbox", "sandbox_id", item.ID, "error", err)
	}
}

func limitsToProto(limits db.SandboxLimits) *paasv1.SandboxLimits {
	return &paasv1.SandboxLimits{Mode: limits.Mode, Connections: limits.Connections, Mbit: limits.Mbit, Destinations: limits.Destinations}
}

func (service SandboxService) GetSandboxLimits(ctx context.Context, _ *paasv1.GetSandboxLimitsRequest) (*paasv1.GetSandboxLimitsResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	limits, err := db.GetSandboxLimits(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, sandboxError("read the limits", err)
	}
	return &paasv1.GetSandboxLimitsResponse{Limits: limitsToProto(limits)}, nil
}

func (service SandboxService) SetSandboxLimits(ctx context.Context, request *paasv1.SetSandboxLimitsRequest) (*paasv1.SetSandboxLimitsResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org, asked := identity.OrganizationID, request.GetLimits()
	limits := db.SandboxLimits{Mode: asked.GetMode(), Connections: asked.GetConnections(), Mbit: asked.GetMbit(), Destinations: asked.GetDestinations()}
	if err := db.SetSandboxLimits(ctx, service.pool, org, limits, db.AuditActor{UserID: identity.UserID, Email: identity.Email}); err != nil {
		return nil, sandboxError("change the limits", err)
	}
	// The nodes get them with their next list (sandboxListEvery).
	return &paasv1.SetSandboxLimitsResponse{Limits: limitsToProto(limits)}, nil
}

func (service SandboxService) ListSandboxUsage(ctx context.Context, request *paasv1.ListSandboxUsageRequest) (*paasv1.ListSandboxUsageResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	to := time.Now()
	if request.GetTo() > 0 {
		to = time.Unix(request.GetTo(), 0)
	}
	from := to.AddDate(0, 0, -30)
	if request.GetFrom() > 0 {
		from = time.Unix(request.GetFrom(), 0)
	}
	usage, err := db.ListSandboxUsage(ctx, service.pool, identity.OrganizationID, strings.TrimSpace(request.GetProjectId()), from, to, request.GetBy())
	if err != nil {
		return nil, sandboxError("read what was used", err)
	}
	out := &paasv1.ListSandboxUsageResponse{}
	const gbHours = 1024 * 3600
	for _, it := range usage {
		out.Usage = append(out.Usage, &paasv1.SandboxUsage{
			SandboxId: it.SandboxID, SandboxName: it.SandboxName, ProjectId: it.ProjectID, Day: it.Day, RunningSeconds: it.RunningSeconds, CpuSeconds: it.CPUSeconds,
			MemoryGbHours: it.MemoryMBSeconds / gbHours, DiskGbHours: it.DiskMBSeconds / gbHours, SentBytes: it.SentBytes, ReceivedBytes: it.ReceivedBytes,
		})
	}
	return out, nil
}

func (service SandboxService) GetSandboxMetrics(ctx context.Context, request *paasv1.GetSandboxMetricsRequest) (*paasv1.GetSandboxMetricsResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	now, err := db.SandboxesNow(ctx, service.pool, identity.OrganizationID, strings.TrimSpace(request.GetId()))
	if err == nil && (request.GetId() == "" || len(now) != 1) {
		err = db.ErrSandboxNotFound
	}
	if err != nil {
		return nil, sandboxError("read the metrics", err)
	}
	it := now[0]
	return &paasv1.GetSandboxMetricsResponse{Metrics: &paasv1.SandboxMetrics{
		CpuPercent: it.CPUPercent, MemoryBytes: it.Memory, DiskBytes: it.Disk, SentBytes: it.SentBytes, ReceivedBytes: it.ReceivedBytes,
	}}, nil
}
