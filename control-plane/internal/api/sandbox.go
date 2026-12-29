package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SandboxService struct {
	pool *pgxpool.Pool
}

func NewSandboxService(pool *pgxpool.Pool) SandboxService {
	return SandboxService{pool: pool}
}

func sandboxToProto(item db.Sandbox) *paasv1.Sandbox {
	return &paasv1.Sandbox{
		Id:         item.ID,
		ProjectId:  item.ProjectID,
		Name:       item.Name,
		Template:   item.Template,
		Status:     db.SandboxStatus(item.State),
		TtlSeconds: item.TTLSeconds,
		Cpu:        item.CPU,
		MemoryMb:   item.MemoryMB,
		EgressMode: item.EgressMode,
		ExpiresAt:  item.ExpiresAt.Unix(),
		PoolReady:  item.PoolReady,
	}
}

func (service SandboxService) ListSandboxes(ctx context.Context, request *paasv1.ListSandboxesRequest) (*paasv1.ListSandboxesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSandboxes(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, internalError("list sandboxes", err)
	}
	out := make([]*paasv1.Sandbox, 0, len(items))
	for _, item := range items {
		out = append(out, sandboxToProto(item))
	}
	return &paasv1.ListSandboxesResponse{Sandboxes: out, Available: db.SandboxesAvailable(ctx)}, nil
}

func (service SandboxService) CreateSandbox(ctx context.Context, request *paasv1.CreateSandboxRequest) (*paasv1.CreateSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	wanted, err := db.NormalizeSandbox(db.Sandbox{
		ProjectID:  request.GetProjectId(),
		Name:       request.GetName(),
		Template:   request.GetTemplate(),
		TTLSeconds: request.GetTtlSeconds(),
		CPU:        request.GetCpu(),
		MemoryMB:   request.GetMemoryMb(),
		EgressMode: request.GetEgressMode(),
	})
	if err != nil {
		return nil, createSandboxError(err)
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, wanted.ProjectID, db.QuotaDelta{
		AdditionalCPU:       wanted.CPU,
		AdditionalMemoryMB:  int64(wanted.MemoryMB),
		AdditionalSandboxes: 1,
	}); err != nil {
		return nil, err
	}
	item, err := db.CreateSandbox(ctx, service.pool, identity.OrganizationID, wanted)
	if err != nil {
		return nil, createSandboxError(err)
	}
	if teamID, teamErr := db.TeamIDForProject(ctx, service.pool, identity.OrganizationID, request.GetProjectId()); teamErr == nil {
		_ = db.RecordUsage(ctx, service.pool, identity.OrganizationID, teamID, "sandbox", 1, "count", map[string]string{"sandbox_id": item.ID})
	}
	return &paasv1.CreateSandboxResponse{Sandbox: sandboxToProto(item)}, nil
}

func (service SandboxService) DestroySandbox(ctx context.Context, request *paasv1.DestroySandboxRequest) (*paasv1.DestroySandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.DestroySandbox(ctx, service.pool, identity.OrganizationID, request.GetId()); err != nil {
		if errors.Is(err, db.ErrSandboxNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, "sandbox not found")
		}
		return nil, internalError("destroy sandbox", err)
	}
	return &paasv1.DestroySandboxResponse{}, nil
}

func (service SandboxService) ExecSandbox(ctx context.Context, request *paasv1.ExecSandboxRequest) (*paasv1.ExecSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	// Exec runs arbitrary commands on the sandbox host; same role bar as Create/Run/Destroy.
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	sandboxID := strings.TrimSpace(request.GetId())
	if sandboxID == "" {
		return nil, invalidArgument("id is required")
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, sandboxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || strings.Contains(err.Error(), "no rows") {
			return nil, connect.NewError(connect.CodeNotFound, "sandbox not found")
		}
		return nil, internalError("get sandbox", err)
	}
	argv := request.GetCommand()
	if len(argv) == 0 {
		argv = []string{"true"}
	}
	if item.ExpiresAt.Before(time.Now()) && item.State != db.SandboxDeleted {
		item.State = db.SandboxExpired
	}
	switch item.State {
	case db.SandboxDeleted, db.SandboxExpired:
		return &paasv1.ExecSandboxResponse{
			Output:   fmt.Sprintf("sandbox %s is %s\n", item.Name, db.SandboxStatus(item.State)),
			ExitCode: 1,
			Runtime:  "none",
		}, nil
	case db.SandboxCreating:
		return &paasv1.ExecSandboxResponse{
			Output:   fmt.Sprintf("sandbox %s (%s) is not ready yet\n", item.Name, db.SandboxStatus(item.State)),
			ExitCode: 1,
			Runtime:  "none",
		}, nil
	}
	timeout := sandboxExecTimeout(request.GetTimeoutSeconds())
	output, exitCode, execErr := db.ExecInSandbox(ctx, item, argv, timeout)
	if errors.Is(execErr, db.ErrHostedSandbox) {
		return nil, failedPrecondition(execErr.Error())
	}
	if execErr != nil {
		return &paasv1.ExecSandboxResponse{
			Output:   fmt.Sprintf("[%s] exec error: %v\n%s", item.Name, execErr, output),
			ExitCode: 1,
			Runtime:  sandboxRuntime,
		}, nil
	}
	header := fmt.Sprintf("[%s] template=%s status=%s pool_ready=%v runtime=%s\n$ %s\n",
		item.Name, item.Template, db.SandboxStatus(item.State), item.PoolReady, sandboxRuntime, strings.Join(argv, " "))
	return &paasv1.ExecSandboxResponse{Output: header + output, ExitCode: exitCode, Runtime: sandboxRuntime}, nil
}

func (service SandboxService) RunSandbox(ctx context.Context, request *paasv1.RunSandboxRequest) (*paasv1.RunSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	argv := request.GetCommand()
	if len(argv) == 0 {
		return nil, invalidArgument("command is required")
	}
	name := strings.TrimSpace(request.GetName())
	if name == "" {
		name = fmt.Sprintf("run-%d", time.Now().UnixNano())
	}
	ttl := request.GetTtlSeconds()
	if ttl <= 0 {
		ttl = 600
	}
	wanted, err := db.NormalizeSandbox(db.Sandbox{
		ProjectID:  projectID,
		Name:       name,
		Template:   request.GetTemplate(),
		TTLSeconds: ttl,
		CPU:        request.GetCpu(),
		MemoryMB:   request.GetMemoryMb(),
		EgressMode: request.GetEgressMode(),
	})
	if err != nil {
		return nil, createSandboxError(err)
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, wanted.ProjectID, db.QuotaDelta{
		AdditionalCPU:       wanted.CPU,
		AdditionalMemoryMB:  int64(wanted.MemoryMB),
		AdditionalSandboxes: 1,
	}); err != nil {
		return nil, err
	}
	item, err := db.CreateSandbox(ctx, service.pool, identity.OrganizationID, wanted)
	if err != nil {
		return nil, createSandboxError(err)
	}
	if teamID, teamErr := db.TeamIDForProject(ctx, service.pool, identity.OrganizationID, projectID); teamErr == nil {
		_ = db.RecordUsage(ctx, service.pool, identity.OrganizationID, teamID, "sandbox", 1, "count", map[string]string{"sandbox_id": item.ID})
	}

	timeout := sandboxExecTimeout(request.GetTimeoutSeconds())
	output, exitCode, execErr := db.ExecInSandbox(ctx, item, argv, timeout)
	// Also when the client is gone.
	if err := db.DestroySandbox(context.WithoutCancel(ctx), service.pool, identity.OrganizationID, item.ID); err != nil {
		slog.Warn("destroy one-shot sandbox", "sandbox_id", item.ID, "error", err)
	}
	if execErr != nil {
		output = fmt.Sprintf("[%s] exec error: %v\n%s", item.Name, execErr, output)
		exitCode = 1
	}
	header := fmt.Sprintf("[%s] template=%s runtime=%s\n$ %s\n",
		item.Name, item.Template, sandboxRuntime, strings.Join(argv, " "))
	if request.GetPreferMicrovm() {
		header += "note: micro-VM sandboxes cannot run commands yet (#342), so this ran in a container\n"
	}
	output = header + output

	item.State = db.SandboxDeleted

	return &paasv1.RunSandboxResponse{
		Sandbox:  sandboxToProto(item),
		Output:   output,
		ExitCode: exitCode,
		Runtime:  sandboxRuntime,
	}, nil
}

// Commands always run in a container. A micro-VM would start, ignore the command and report success,
// because its init cannot receive one yet (#340, #342).
const sandboxRuntime = "container"

func sandboxExecTimeout(requested int32) time.Duration {
	sec := requested
	if sec <= 0 {
		if env := strings.TrimSpace(os.Getenv("NORIX_SANDBOX_EXEC_TIMEOUT")); env != "" {
			if parsed, err := time.ParseDuration(env); err == nil && parsed > 0 {
				return parsed
			}
			var n int32
			if _, err := fmt.Sscanf(env, "%d", &n); err == nil && n > 0 {
				sec = n
			}
		}
	}
	if sec <= 0 {
		sec = 60
	}
	if sec > 600 {
		sec = 600
	}
	return time.Duration(sec) * time.Second
}

// createSandboxError explains to the user what they can fix.
func createSandboxError(err error) error {
	switch {
	case errors.Is(err, db.ErrInvalidSandbox):
		return invalidArgument(err.Error())
	case errors.Is(err, db.ErrNoContainerEngine), errors.Is(err, db.ErrHostedSandbox):
		return failedPrecondition(err.Error())
	default:
		return internalError("create sandbox", err)
	}
}
