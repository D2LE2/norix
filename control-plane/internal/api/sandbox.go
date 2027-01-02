package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
	"github.com/D2LE2/norix/control-plane/internal/sandboxagents"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/D2LE2/norix/control-plane/internal/sandboxkits"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SandboxService struct {
	pool *pgxpool.Pool
}

func NewSandboxService(pool *pgxpool.Pool) SandboxService {
	return SandboxService{pool: pool}
}

func sandboxState(state string) paasv1.SandboxState {
	return paasv1.SandboxState(paasv1.SandboxState_value["SANDBOX_STATE_"+strings.ToUpper(state)])
}

func sandboxToProto(item db.Sandbox) *paasv1.Sandbox {
	state := sandboxState(item.State)
	out := &paasv1.Sandbox{
		Id:                 item.ID,
		ProjectId:          item.ProjectID,
		Name:               item.Name,
		Template:           item.Template,
		Status:             db.SandboxStatus(item.State),
		TtlSeconds:         item.TTLSeconds,
		Cpu:                item.CPU,
		MemoryMb:           item.MemoryMB,
		EgressMode:         item.EgressMode,
		ExpiresAt:          item.ExpiresAt.Unix(),
		PoolReady:          item.PoolReady,
		State:              state,
		StateMessage:       item.StateMessage,
		Isolation:          item.Isolation,
		Tier:               item.Tier,
		NodeId:             item.NodeID,
		NodeName:           item.NodeName,
		IdleTimeoutSeconds: item.IdleSeconds,
		LastActiveAt:       item.LastActiveAt.Unix(),
		CreatedAt:          item.CreatedAt.Unix(),
		EgressAllow:        item.EgressAllow,
		DiskMb:             item.DiskMB,
		SecretNames:        item.SecretNames,
		AgentPending:       item.AgentAllow != nil,
		IdentityAudience:   item.IdentityAudience,
		IdentitySubject:    db.SandboxSubject(item),
		SnapshotId:         item.SnapshotID,
		Volumes:            mountsToProto(item.Volumes),
		Credentials:        credentialsToProto(item.Credentials),
		IdleAction:         item.IdleAction,
		Model:              modelUseToProto(item),
		Record:             item.Record,
		SessionId:          item.SessionID,
		SessionAddress:     sessionAddress(item.SessionName),
		Git:                gitToProto(item.Git),
	}
	out.Agent, _ = strings.CutPrefix(item.Template, db.SandboxAgentPrefix)
	if out.Agent == item.Template {
		out.Agent = ""
	}
	out.Kit = item.Env[sandboxkits.Variable]
	for _, port := range item.Ports {
		if port.Access == sandboxKitAccess {
			out.KitOpen = true
			continue
		}
		out.Ports = append(out.Ports, &paasv1.SandboxPort{Port: port.Port, Access: port.Access, Domain: port.Domain, Url: sandboxPortURL(item, port.Port)})
	}
	return out
}

// sandboxError tells the client what happened, with a reason that a program can read.
func sandboxError(operation string, err error) error {
	var problem *db.SandboxProblem
	reason := db.SandboxReason(0)
	if ready := (*connect.Error)(nil); errors.As(err, &ready) {
		return ready
	}
	switch {
	case errors.As(err, &problem):
		reason = problem.Reason
	case errors.Is(err, db.ErrInvalidSandbox):
		reason = db.SandboxInvalid
	case errors.Is(err, db.ErrSandboxNotFound):
		reason = db.SandboxNotFound
	case errors.Is(err, db.ErrNoContainerEngine), errors.Is(err, db.ErrHostedSandbox):
		reason = db.SandboxNoNode
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "the client went away")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "it took too long")
	default:
		return internalError(operation, err)
	}
	return withSandboxReason(connect.NewError(sandboxCodes[reason], err.Error()), reason)
}

var sandboxCodes = map[db.SandboxReason]connect.Code{
	db.SandboxInvalid:       connect.CodeInvalidArgument,
	db.SandboxNotFound:      connect.CodeNotFound,
	db.SandboxQuota:         connect.CodeFailedPrecondition, // The one of 1.0.0.
	db.SandboxNoNode:        connect.CodeFailedPrecondition,
	db.SandboxIsolation:     connect.CodeFailedPrecondition,
	db.SandboxNodeOffline:   connect.CodeUnavailable,
	db.SandboxNotRunning:    connect.CodeFailedPrecondition,
	db.SandboxFileError:     connect.CodeFailedPrecondition,
	db.SandboxUnsupported:   connect.CodeUnimplemented,
	db.SandboxStart:         connect.CodeFailedPrecondition,
	db.SandboxPolicyRefuses: connect.CodePermissionDenied,
}

func withSandboxReason(err *connect.Error, reason db.SandboxReason) error {
	detail, detailErr := connectproto.NewErrorDetail(&paasv1.SandboxError{Reason: paasv1.SandboxErrorReason(reason)})
	if detailErr != nil {
		return err
	}
	return err.WithDetail(detail)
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
	available, err := db.HasSandboxNode(ctx, service.pool, identity.OrganizationID, sandboxhub.Default.Nodes())
	if err != nil {
		return nil, internalError("look for nodes", err)
	}
	return &paasv1.ListSandboxesResponse{Sandboxes: out, Available: available || db.SandboxesAvailable(ctx)}, nil
}

// mutator is who can create and use sandboxes: commands run on a server of the organization.
func (service SandboxService) mutator(ctx context.Context) (auth.SessionIdentity, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return identity, err
	}
	return identity, requireMutator(identity)
}

func (service SandboxService) audit(ctx context.Context, identity auth.SessionIdentity, action string, item db.Sandbox, more map[string]string) {
	if more == nil {
		more = map[string]string{}
	}
	more["name"] = item.Name
	if err := db.RecordAudit(context.WithoutCancel(ctx), service.pool, identity.OrganizationID, "sandbox."+action, "sandbox", item.ID,
		db.AuditActor{UserID: identity.UserID, Email: identity.Email}, more); err != nil {
		slog.Error("audit of a sandbox", "error", err)
	}
}

func (service SandboxService) GetSandbox(ctx context.Context, request *paasv1.GetSandboxRequest) (*paasv1.GetSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("get sandbox", err)
	}
	_, domain := sandboxPortBase()
	out := sandboxToProto(item)
	if err := service.withProofs(ctx, identity.OrganizationID, item, out.Ports); err != nil {
		return nil, err
	}
	if err := service.withModelMonth(ctx, item, out.Model); err != nil {
		return nil, err
	}
	return &paasv1.GetSandboxResponse{Sandbox: out, PortsAvailable: domain != ""}, nil
}

func (service SandboxService) GetSandboxPlace(ctx context.Context, request *paasv1.GetSandboxPlaceRequest) (*paasv1.GetSandboxPlaceResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	asked := db.Sandbox{ProjectID: "any", Name: "any", MemoryMB: request.GetMemoryMb(), CPU: request.GetCpu(), Isolation: request.GetIsolation()}
	if id := request.GetAgent(); id != "" {
		agent, err := sandboxagents.ByID(id)
		if err != nil {
			return nil, sandboxError("find a place", db.SandboxProblemf(db.SandboxInvalid, "%s", err))
		}
		if asked.MemoryMB == 0 {
			asked.MemoryMB = agent.MemoryMB
		}
	}
	if request.GetNetwork() || request.GetAgent() != "" {
		asked.EgressMode = "open"
	}
	if asked, err = db.NormalizeSandbox(asked); err != nil {
		return nil, sandboxError("find a place", err)
	}
	choices, err := db.SandboxPlace(ctx, service.pool, identity.OrganizationID, asked, sandboxhub.Default.Nodes())
	out := &paasv1.GetSandboxPlaceResponse{}
	for _, it := range choices {
		if it.Chosen {
			out.NodeName, out.Tier = it.Name, it.Tier
		}
		out.Nodes = append(out.Nodes, &paasv1.SandboxNodeChoice{
			NodeName: it.Name, Chosen: it.Chosen, Reason: it.Reason, Tier: it.Tier, Sandboxes: int32(it.Used), FreeMemoryMb: max(it.FreeMB, 0), FreeCpu: max(it.FreeCPU, 0),
		})
	}
	var problem *db.SandboxProblem
	// As in create: without a node, a simple one starts on the server of the panel.
	if errors.As(err, &problem) && problem.Reason == db.SandboxNoNode && asked.EgressMode != "open" && !db.HostedMode() && db.SandboxesAvailable(ctx) {
		return &paasv1.GetSandboxPlaceResponse{Tier: db.SandboxTierContainer}, nil
	}
	if problem != nil && request.GetExplain() {
		out.Problem, err = problem.Message, nil
	}
	if err != nil {
		return nil, sandboxError("find a place", err)
	}
	return out, nil
}

func (service SandboxService) CreateSandbox(ctx context.Context, request *paasv1.CreateSandboxRequest) (*paasv1.CreateSandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := service.createAsked(ctx, identity, request, false)
	if err != nil {
		return nil, err
	}
	return &paasv1.CreateSandboxResponse{Sandbox: sandboxToProto(item)}, nil
}

// askedSandbox is what a request says. With spare, it leaves room for the rest.
func (service SandboxService) askedSandbox(ctx context.Context, org string, request *paasv1.CreateSandboxRequest, spare bool) (db.Sandbox, error) {
	if request.GetSessionId() != "" && request.GetTtlSeconds() == 0 {
		request.TtlSeconds = db.MaxSandboxTTLSeconds // Until the session ends.
	}
	model, err := service.modelForSandbox(ctx, org, request.GetModelId())
	if err != nil {
		return db.Sandbox{}, err
	}
	return withSandboxAgent(request.GetAgent(), db.Sandbox{
		ProjectID:   request.GetProjectId(),
		Name:        request.GetName(),
		Template:    request.GetTemplate(),
		TTLSeconds:  request.GetTtlSeconds(),
		CPU:         request.GetCpu(),
		MemoryMB:    request.GetMemoryMb(),
		EgressMode:  request.GetEgressMode(),
		Isolation:   request.GetIsolation(),
		IdleSeconds: request.GetIdleTimeoutSeconds(),
		EgressAllow: request.GetEgressAllow(),
		Env:         request.GetEnv(),
		DiskMB:      request.GetDiskMb(),

		IdentityAudience: request.GetIdentityAudience(),
		SnapshotID:       request.GetSnapshotId(),
		Volumes:          mountsFromProto(request.GetVolumes()),
		Credentials:      credentialsFromProto(request.GetCredentials()),
		IdleAction:       request.GetIdleAction(),
		DoNotAsk:         request.GetDoNotAsk(),
		ModelID:          model.ID,
		ModelProvider:    model.Provider,
		Record:           request.GetRecord(),
		SessionID:        request.GetSessionId(),
		Spare:            spare,
		NeedsNode:        spare,
	}, request.GetSecrets())
}

func (service SandboxService) createAsked(ctx context.Context, identity auth.SessionIdentity, request *paasv1.CreateSandboxRequest, spare bool) (db.Sandbox, error) {
	asked, err := service.askedSandbox(ctx, identity.OrganizationID, request, spare)
	if err != nil {
		return db.Sandbox{}, sandboxError("create sandbox", err)
	}
	var code gitSource
	if request.GetGit() != nil {
		if code, err = service.findGit(ctx, identity.OrganizationID, request.GetGit()); err != nil {
			return db.Sandbox{}, sandboxError("create sandbox", err)
		}
		asked.NeedsNode = true
	}
	item, err := service.create(ctx, identity, asked, request.GetSecrets())
	if err != nil {
		return db.Sandbox{}, err
	}
	if request.GetGit() != nil {
		with, err := service.putGit(ctx, item, code)
		if err != nil {
			if destroyErr := service.destroy(context.WithoutCancel(ctx), identity.OrganizationID, item.ID); destroyErr != nil {
				slog.Warn("a sandbox without its code stays", "sandbox", item.ID, "error", destroyErr)
			}
			return db.Sandbox{}, sandboxError("create sandbox", err)
		}
		item = with
	}
	if err := service.withKitStarted(ctx, item); err != nil {
		if destroyErr := service.destroy(context.WithoutCancel(ctx), identity.OrganizationID, item.ID); destroyErr != nil {
			slog.Warn("a sandbox whose programs did not start stays", "sandbox", item.ID, "error", destroyErr)
		}
		return db.Sandbox{}, sandboxError("create sandbox", err)
	}
	return item, nil
}

// create makes the sandbox on a node and waits until it runs. Without a node for it, what 1.0.0 could do still
// runs on the server of the panel, if the person did not ask for more.
func (service SandboxService) create(ctx context.Context, identity auth.SessionIdentity, asked db.Sandbox, secrets map[string]string) (db.Sandbox, error) {
	asked, wanted, err := service.complete(ctx, identity.OrganizationID, asked)
	if err == nil && asked.PreparedFor == "" { // The one of a template was looked at before.
		err = service.checkPolicy(ctx, identity, wanted)
	}
	if err == nil && db.SandboxNameReserved(wanted.Name) {
		err = db.SandboxProblemf(db.SandboxInvalid, "a name cannot start with warm-")
	}
	if err == nil {
		err = db.CheckSandboxVariables(wanted.Env, secrets)
		if err == nil {
			err = db.CheckSandboxIdentity(identity.OrganizationID, wanted)
		}
		if err == nil {
			// They are read once, now, and saved encrypted until the sandbox ends (#483).
			secrets, err = db.SandboxExternalSecrets(ctx, service.pool, identity.OrganizationID, wanted.ProjectID, wanted.Env, secrets)
		}
		if err == nil && len(wanted.Credentials) > 0 {
			err = service.externalCredentials(ctx, identity.OrganizationID, wanted.ProjectID, wanted.Credentials)
		}
	}
	if err != nil {
		return wanted, sandboxError("create sandbox", err)
	}
	org := identity.OrganizationID
	if err := service.quota(ctx, org, wanted); err != nil {
		return wanted, err
	}
	item, err := db.CreateSandboxOnNode(ctx, service.pool, org, wanted, secrets, sandboxhub.Default.Nodes())
	var problem *db.SandboxProblem
	if wanted.SnapshotID != "" && err == nil {
		sandboxCopyThere.Add(1)
	} else if wanted.SnapshotID != "" && errors.As(err, &problem) && slices.Contains([]db.SandboxReason{db.SandboxNoNode, db.SandboxNodeOffline, db.SandboxIsolation}, problem.Reason) {
		// The nodes that have the copy cannot take it. Another one can, if the copy is also outside.
		if brought, bringErr := service.bringSnapshot(ctx, org, wanted); brought {
			sandboxCopyBrought.Add(1)
			item, err = db.CreateSandboxOnNode(ctx, service.pool, org, wanted, secrets, sandboxhub.Default.Nodes())
		} else if bringErr != nil {
			err = bringErr
		}
	}
	onlyNode := asked.PreparedFor != "" || asked.IdleSeconds != 0 || asked.DiskMB != 0 || len(asked.EgressAllow)+len(asked.Env)+len(secrets) > 0 || asked.IdentityAudience != "" || wanted.Isolation == db.SandboxRequireGVisor || wanted.Isolation == db.SandboxRequireMicroVM || asked.SnapshotID != "" || len(asked.Volumes)+len(asked.Credentials) > 0 || asked.ModelID != "" || wanted.Record || asked.SessionID != "" || asked.NeedsNode
	if errors.As(err, &problem) && problem.Reason == db.SandboxNoNode && !onlyNode && !db.HostedMode() && db.SandboxesAvailable(ctx) {
		item, err = db.CreateSandbox(ctx, service.pool, org, wanted)
	}
	if err != nil {
		return wanted, sandboxError("create sandbox", err)
	}
	if teamID, err := db.TeamIDForProject(ctx, service.pool, org, item.ProjectID); err == nil {
		_ = db.RecordUsage(ctx, service.pool, org, teamID, "sandbox", 1, "count", map[string]string{"sandbox_id": item.ID})
	}
	if item.State == db.SandboxRunning && item.NodeID != "" {
		go service.fillPools(context.WithoutCancel(ctx), org) // Another one, in the place of this.
	}
	service.audit(ctx, identity, "created", item, map[string]string{"tier": item.Tier, "node": item.NodeName, "egress": egressForAudit(item.EgressMode, item.EgressAllow)})
	if item.NodeID == "" {
		return item, nil
	}
	tellSandboxNode(ctx, service.pool, org, item.NodeID)
	if item.State == db.SandboxRunning && (item.EgressMode != "restricted" || len(item.EgressAllow)+len(item.Credentials) > 0 || item.ModelID != "") {
		item.Credentials = wanted.Credentials
		err = applySandboxEgress(ctx, service.pool, item, true) // It was ready, and with nothing open.
	}
	if err == nil {
		item, err = waitSandbox(ctx, service.pool, org, item.ID, db.SandboxCreating, sandboxStart)
	}
	if err == nil && item.State == db.SandboxFailed {
		err = db.SandboxProblemf(db.SandboxStart, "the sandbox could not start: %s", item.StateMessage)
	}
	if err != nil {
		// Nobody knows about this sandbox, so nobody would remove it.
		service.destroy(context.WithoutCancel(ctx), org, item.ID)
		return item, sandboxError("start sandbox", err)
	}
	return item, nil
}

func egressForAudit(mode string, allow []string) string {
	return strings.TrimSpace(mode + " " + strings.Join(allow, " "))
}

func (service SandboxService) quota(ctx context.Context, org string, item db.Sandbox) error {
	err := enforceProjectQuota(ctx, service.pool, org, item.ProjectID, db.QuotaDelta{
		AdditionalCPU:       item.CPU,
		AdditionalMemoryMB:  int64(item.MemoryMB),
		AdditionalSandboxes: 1,
	})
	var refused *connect.Error
	if errors.As(err, &refused) && refused.Code() == connect.CodeFailedPrecondition {
		return withSandboxReason(refused, db.SandboxQuota)
	}
	return err
}

func (service SandboxService) destroy(ctx context.Context, org, id string) error {
	if err := db.DestroySandbox(ctx, service.pool, org, id); err != nil {
		return err
	}
	if item, err := db.GetSandbox(ctx, service.pool, org, id); err == nil {
		tellSandboxNode(ctx, service.pool, org, item.NodeID)
	}
	return nil
}

func (service SandboxService) DestroySandbox(ctx context.Context, request *paasv1.DestroySandboxRequest) (*paasv1.DestroySandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	if err := service.destroy(ctx, identity.OrganizationID, request.GetId()); err != nil {
		return nil, sandboxError("destroy sandbox", err)
	}
	item, _ := db.GetSandbox(ctx, service.pool, identity.OrganizationID, request.GetId()) // its name
	item.ID = request.GetId()
	service.audit(ctx, identity, "destroyed", item, nil)
	return &paasv1.DestroySandboxResponse{}, nil
}

// move changes the state of a sandbox of a node, tells it, and waits until it is done.
func (service SandboxService) move(ctx context.Context, id, to, done string) (*paasv1.Sandbox, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	item, err := db.GetSandbox(ctx, service.pool, org, id)
	if err == nil && item.NodeID == "" {
		err = db.SandboxProblemf(db.SandboxUnsupported, "a sandbox on the server of the panel cannot stop and start: connect a node and create it again")
	}
	if err == nil && item.State != to && item.State != done {
		if !db.SandboxCanMove(item.State, to) {
			err = db.SandboxProblemf(db.SandboxNotRunning, "the sandbox %s is %s, and it cannot change", item.Name, item.State)
		} else if item, err = db.MoveSandbox(ctx, service.pool, org, id, to); err == nil {
			service.audit(ctx, identity, to, item, nil)
			tellSandboxNode(ctx, service.pool, org, item.NodeID)
		}
	}
	if err == nil {
		item, err = waitSandbox(ctx, service.pool, org, id, to, sandboxStart)
	}
	if err == nil && item.State == db.SandboxFailed {
		err = db.SandboxProblemf(db.SandboxStart, "the sandbox failed: %s", item.StateMessage)
	}
	if err != nil {
		return nil, sandboxError("change sandbox", err)
	}
	return sandboxToProto(item), nil
}

func (service SandboxService) StartSandbox(ctx context.Context, request *paasv1.StartSandboxRequest) (*paasv1.StartSandboxResponse, error) {
	item, err := service.move(ctx, request.GetId(), db.SandboxCreating, db.SandboxRunning)
	return &paasv1.StartSandboxResponse{Sandbox: item}, err
}

func (service SandboxService) StopSandbox(ctx context.Context, request *paasv1.StopSandboxRequest) (*paasv1.StopSandboxResponse, error) {
	item, err := service.move(ctx, request.GetId(), db.SandboxStopping, db.SandboxStopped)
	return &paasv1.StopSandboxResponse{Sandbox: item}, err
}

func (service SandboxService) ExtendSandbox(ctx context.Context, request *paasv1.ExtendSandboxRequest) (*paasv1.ExtendSandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err == nil && item.NodeID == "" {
		err = db.SandboxProblemf(db.SandboxUnsupported, "a sandbox on the server of the panel cannot have more time: connect a node and create it again")
	}
	if err == nil {
		item, err = db.ExtendSandbox(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetTtlSeconds())
	}
	if err == nil && item.ExpiresAt.Before(time.Now()) {
		err = db.SandboxProblemf(db.SandboxNotRunning, "the sandbox %s ended", item.Name)
	}
	if err != nil {
		return nil, sandboxError("extend sandbox", err)
	}
	service.audit(ctx, identity, "extended", item, nil)
	tellSandboxNode(ctx, service.pool, identity.OrganizationID, item.NodeID)
	return &paasv1.ExtendSandboxResponse{Sandbox: sandboxToProto(item)}, nil
}

func (service SandboxService) SetSandboxEgress(ctx context.Context, request *paasv1.SetSandboxEgressRequest) (*paasv1.SetSandboxEgressResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	item, err := db.GetSandbox(ctx, service.pool, org, request.GetId())
	less := false
	if err == nil {
		// With the rules of a new one.
		oldMode, oldAllow := item.EgressMode, item.EgressAllow
		item.EgressMode, item.EgressAllow = request.GetEgressMode(), request.GetEgressAllow()
		// Its credentials do not change, and here they come without their values.
		credentials := item.Credentials
		item.Credentials = nil
		before := item
		before.EgressMode, before.EgressAllow = oldMode, oldAllow
		item, err = db.NormalizeSandbox(item)
		item.Credentials = credentials
		less = db.SandboxOpensLess(before, item)
	}
	if err == nil && !less { // To close is always possible, also after the rules changed.
		err = service.checkPolicy(ctx, identity, item)
	}
	if err == nil {
		err = db.CheckSandboxNetwork(ctx, service.pool, org, item)
	}
	if err == nil {
		item, err = db.SetSandboxEgress(ctx, service.pool, org, item.ID, item.EgressMode, item.EgressAllow)
	}
	if err != nil {
		return nil, sandboxError("change the network of a sandbox", err)
	}
	service.audit(ctx, identity, "egress", item, map[string]string{"egress": egressForAudit(item.EgressMode, item.EgressAllow)})
	tellSandboxNode(ctx, service.pool, org, item.NodeID)
	if item.State == db.SandboxRunning {
		if err := applySandboxEgress(ctx, service.pool, item, false); err != nil {
			return nil, sandboxError("change the network of a sandbox", err)
		}
	}
	return &paasv1.SetSandboxEgressResponse{Sandbox: sandboxToProto(item)}, nil
}

// applySandboxEgress returns when the node has the new rules: who closes the network has to know that it is closed.
// Without `credentials`, it keeps the ones that it has.
func applySandboxEgress(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, credentials bool) error {
	item, err := db.SandboxWithHolds(ctx, pool, item)
	if err != nil {
		return err
	}
	operation := sandboxOperation{Op: "egress", EgressMode: item.EgressMode, EgressAllow: item.EgressAllow}
	if credentials {
		all, err := db.NodeCredentials(ctx, pool, item)
		if err != nil {
			return err
		}
		operation.Credentials = &all
	}
	stream, err := openSandbox(ctx, pool, item, operation)
	if err != nil {
		return db.SandboxProblemf(db.SandboxNodeOffline, "saved, but the node %s does not answer: it changes when the node is back", item.NodeName)
	}
	defer stream.Close()
	_, err = stream.Outcome(ctx)
	return err
}

func (service SandboxService) ExecSandbox(ctx context.Context, request *paasv1.ExecSandboxRequest) (*paasv1.ExecSandboxResponse, error) {
	// Exec runs arbitrary commands on the sandbox host; same role bar as Create/Run/Destroy.
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	sandboxID := strings.TrimSpace(request.GetId())
	if sandboxID == "" {
		return nil, invalidArgument("id is required")
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, sandboxID)
	if err != nil {
		return nil, sandboxError("get sandbox", err)
	}
	argv := request.GetCommand()
	if len(argv) == 0 {
		argv = []string{"true"}
	}
	if item.NodeID != "" {
		if item, err = usableSandbox(ctx, service.pool, identity.OrganizationID, sandboxID); err != nil {
			return nil, sandboxError("run a command", err)
		}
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
	output, exitCode, err := service.run(ctx, item, argv, sandboxExecTimeout(request.GetTimeoutSeconds()))
	if err != nil {
		return nil, sandboxError("run a command", err)
	}
	header := fmt.Sprintf("[%s] template=%s status=%s pool_ready=%v runtime=%s\n$ %s\n",
		item.Name, item.Template, db.SandboxStatus(item.State), item.PoolReady, item.Tier, strings.Join(argv, " "))
	return &paasv1.ExecSandboxResponse{Output: header + output, ExitCode: exitCode, Runtime: item.Tier}, nil
}

// run is a command with its whole output together, up to 1 MiB.
func (service SandboxService) run(ctx context.Context, item db.Sandbox, argv []string, timeout time.Duration) (string, int32, error) {
	if item.NodeID == "" {
		output, code, err := db.ExecInSandbox(ctx, item, argv, timeout)
		if err != nil && !errors.Is(err, db.ErrHostedSandbox) {
			return fmt.Sprintf("[%s] exec error: %v\n%s", item.Name, err, output), 1, nil
		}
		return output, code, err
	}
	if err := service.holdCommand(ctx, item, argv, ""); err != nil {
		return "", 1, err
	}
	stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{Op: "exec", Logged: true, Command: argv, TimeoutSeconds: int32(timeout.Seconds())})
	if err != nil {
		return "", 1, err
	}
	defer stream.Close()
	_ = stream.End()
	var output []byte
	cut := false
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", 1, sandboxStreamError(err)
		}
		free := db.MaxSandboxOutput - len(output)
		cut = cut || len(chunk.Data) > free
		output = append(output, chunk.Data[:min(len(chunk.Data), free)]...)
	}
	outcome, err := stream.Outcome(ctx)
	if err == nil {
		service.saveCommand(ctx, item, argv, outcome)
	}
	text := strings.ToValidUTF8(string(output), "\uFFFD")
	if cut {
		text += "\n(output cut at 1 MiB)\n"
	}
	if outcome.TimedOut {
		text += fmt.Sprintf("\n(stopped after %ds)\n", int(timeout.Seconds()))
	}
	return text, outcome.Code, err
}

// maxSandboxStdin goes in one message. For more there are files.
const maxSandboxStdin = 1 << 20

func (service SandboxService) StreamExecSandbox(ctx context.Context, request *paasv1.StreamExecSandboxRequest, out paasv1connect.SandboxServiceStreamExecSandboxServerStream) error {
	return service.streamExec(ctx, request, request.GetCommand(), out.Send)
}

// streamExec saves `shown` in the history as the command.
func (service SandboxService) streamExec(ctx context.Context, request *paasv1.StreamExecSandboxRequest, shown []string, send func(*paasv1.StreamExecSandboxResponse) error) error {
	identity, err := service.mutator(ctx)
	if err != nil {
		return err
	}
	switch {
	case len(request.GetCommand()) == 0:
		err = db.SandboxProblemf(db.SandboxInvalid, "the command is missing")
	case len(request.GetStdin()) > maxSandboxStdin:
		err = db.SandboxProblemf(db.SandboxInvalid, "stdin has more than 1 MiB: write a file first")
	case request.GetTimeoutSeconds() < 0:
		err = db.SandboxProblemf(db.SandboxInvalid, "timeout_seconds cannot be negative")
	default:
		err = db.CheckSandboxVariables(request.GetEnv())
	}
	var item db.Sandbox
	if err == nil {
		item, err = usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	}
	if err == nil {
		err = service.holdCommand(ctx, item, shown, request.GetCwd(), request.GetCommand(), request.GetEnv(), request.GetStdin())
	}
	var stream sandboxStream
	if err == nil {
		stream, err = openSandbox(ctx, service.pool, item, sandboxOperation{
			Op: "exec", Logged: true, Command: request.GetCommand(), Env: request.GetEnv(), Cwd: request.GetCwd(), TimeoutSeconds: request.GetTimeoutSeconds(),
		})
	}
	if err != nil {
		return sandboxError("run a command", err)
	}
	defer stream.Close()
	go func() { // The command can write before it reads.
		if stream.Send(ctx, request.GetStdin()) == nil {
			_ = stream.End()
		}
	}()
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sandboxError("run a command", sandboxStreamError(err))
		}
		event := &paasv1.StreamExecSandboxResponse{Event: &paasv1.StreamExecSandboxResponse_Stdout{Stdout: chunk.Data}}
		if chunk.Channel == sandboxhub.Stderr {
			event.Event = &paasv1.StreamExecSandboxResponse_Stderr{Stderr: chunk.Data}
		}
		if err := send(event); err != nil {
			return err
		}
	}
	outcome, err := stream.Outcome(ctx)
	if err != nil {
		return sandboxError("run a command", err)
	}
	service.saveCommand(ctx, item, shown, outcome)
	return send(&paasv1.StreamExecSandboxResponse{Event: &paasv1.StreamExecSandboxResponse_Exit{Exit: &paasv1.SandboxExit{Code: outcome.Code, TimedOut: outcome.TimedOut}}})
}

func (service SandboxService) RunSandbox(ctx context.Context, request *paasv1.RunSandboxRequest) (*paasv1.RunSandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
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
	item, err := service.create(ctx, identity, db.Sandbox{
		ProjectID:  projectID,
		Name:       name,
		Template:   request.GetTemplate(),
		TTLSeconds: ttl,
		CPU:        request.GetCpu(),
		MemoryMB:   request.GetMemoryMb(),
		EgressMode: request.GetEgressMode(),
	}, nil)
	if err != nil {
		return nil, err
	}
	output, exitCode, execErr := service.run(ctx, item, argv, sandboxExecTimeout(request.GetTimeoutSeconds()))
	// Also when the client is gone.
	if err := service.destroy(context.WithoutCancel(ctx), identity.OrganizationID, item.ID); err != nil {
		slog.Warn("destroy one-shot sandbox", "sandbox_id", item.ID, "error", err)
	}
	if execErr != nil {
		return nil, sandboxError("run a command", execErr)
	}
	header := fmt.Sprintf("[%s] template=%s runtime=%s\n$ %s\n", item.Name, item.Template, item.Tier, strings.Join(argv, " "))
	if request.GetPreferMicrovm() && item.Tier != db.SandboxTierMicroVM {
		header += "note: no node can run a micro-VM now, so this ran in the isolation " + item.Tier + "\n"
	}
	item.State = db.SandboxDeleted
	return &paasv1.RunSandboxResponse{
		Sandbox:  sandboxToProto(item),
		Output:   header + output,
		ExitCode: exitCode,
		Runtime:  item.Tier,
	}, nil
}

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
