package api

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/jackc/pgx/v5/pgxpool"
)

func holdRulesToProto(r *db.HoldRules) *paasv1.SandboxHoldRules {
	if r == nil || len(r.Addresses)+len(r.Credentials)+len(r.Commands) == 0 {
		return nil
	}
	return &paasv1.SandboxHoldRules{Addresses: r.Addresses, Credentials: r.Credentials, Commands: r.Commands}
}

func holdRulesFromProto(r *paasv1.SandboxHoldRules) *db.HoldRules {
	if r == nil {
		return nil
	}
	return &db.HoldRules{Addresses: r.GetAddresses(), Credentials: r.GetCredentials(), Commands: r.GetCommands()}
}

func holdToProto(h db.SandboxHold) *paasv1.SandboxHold {
	return &paasv1.SandboxHold{
		Id: h.ID, ProjectId: h.ProjectID, SandboxId: h.SandboxID, SandboxName: h.SandboxName, Kind: h.Kind, What: h.What, Detail: h.Detail, AskedBy: h.AskedBy,
		State: h.State, AnsweredBy: h.AnsweredBy, CreatedAt: h.CreatedAt.Unix(), Until: h.Until.Unix(),
	}
}

// waitHold asks, and returns when somebody answers or after this time. The question stays.
func waitHold(ctx context.Context, pool *pgxpool.Pool, org string, ask db.HoldAsk, limit time.Duration) (db.SandboxHold, error) {
	end := time.After(limit)
	var first db.SandboxHold
	for {
		changed := sandboxhub.Default.Changed()
		hold, err := db.AskSandboxHold(ctx, pool, org, ask)
		if err != nil || hold.State != db.HoldPending {
			return hold, err
		}
		// The same question again is a new one: the first ended without an answer.
		if first.ID != "" && first.ID != hold.ID {
			first.State = db.HoldExpired
			return first, nil
		}
		first = hold
		select {
		case <-ctx.Done():
			return hold, ctx.Err()
		case <-end:
			return hold, nil
		case <-changed:
		case <-time.After(min(2*time.Second, time.Until(hold.Until)+50*time.Millisecond)): // Another panel can have the answer.
		}
		if time.Now().After(first.Until) {
			first.State = db.HoldExpired
			return first, nil
		}
	}
}

func (service SandboxService) holdCommand(ctx context.Context, item db.Sandbox, shown []string, cwd string, more ...any) error {
	identity, _ := SessionFromContext(ctx)
	return holdCommand(ctx, service.pool, identity, item, shown, cwd, more...)
}

// holdCommand returns when a person accepted the command, if a rule asks for it. `more` is what the command also has:
// with something else, it is another question.
func holdCommand(ctx context.Context, pool *pgxpool.Pool, identity auth.SessionIdentity, item db.Sandbox, shown []string, cwd string, more ...any) error {
	command := strings.Join(shown, " ")
	holds, err := db.SandboxHoldsCommand(ctx, pool, item, command)
	if err != nil || !holds {
		return err
	}
	mark, _ := json.Marshal(append([]any{shown, cwd}, more...))
	hold, err := waitHold(ctx, pool, item.OrganizationID, db.HoldAsk{
		SandboxID: item.ID, Kind: db.HoldCommand, What: command, Detail: cwd, Mark: string(mark), Actor: db.AuditActor{UserID: identity.UserID, Email: identity.Email},
	}, db.HoldTime+time.Second)
	switch {
	case err != nil:
		return err
	case hold.State == db.HoldApproved || hold.State == db.HoldNone:
		return nil
	case hold.State == db.HoldDenied:
		return db.SandboxProblemf(db.SandboxPolicyRefuses, "APPROVAL_DENIED: %s said no to this command", hold.AnsweredBy)
	}
	return db.SandboxProblemf(db.SandboxPolicyRefuses, "APPROVAL_EXPIRED: nobody accepted this command in 10 minutes")
}

func (service SandboxService) ListSandboxHolds(ctx context.Context, request *paasv1.ListSandboxHoldsRequest) (*paasv1.ListSandboxHoldsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	all, err := db.ListSandboxHolds(ctx, service.pool, identity.OrganizationID, request.GetSandboxId(), request.GetWaiting())
	if err != nil {
		return nil, sandboxError("list what waits", err)
	}
	out := &paasv1.ListSandboxHoldsResponse{}
	for _, hold := range all {
		// A command can have a password: who cannot run commands only sees which program it is.
		if hold.Kind == db.HoldCommand && (identity.ReadOnly || requireMutator(identity) != nil) {
			program, _, _ := strings.Cut(hold.What, " ")
			hold.What, hold.Detail = program+" …", ""
		}
		out.Holds = append(out.Holds, holdToProto(hold))
	}
	return out, nil
}

func (service SandboxService) AnswerSandboxHold(ctx context.Context, request *paasv1.AnswerSandboxHoldRequest) (*paasv1.AnswerSandboxHoldResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	hold, err := db.AnswerSandboxHold(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetApprove(), request.GetMinutes(), identity.Token, actorOf(identity))
	if err != nil {
		return nil, sandboxError("answer a sandbox", err)
	}
	// An address opens now, and the connection that waits goes on.
	if hold.Kind == db.HoldAddress && hold.State == db.HoldApproved {
		if item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, hold.SandboxID); err == nil {
			tellSandboxNode(ctx, service.pool, identity.OrganizationID, item.NodeID)
			if err := applySandboxEgress(ctx, service.pool, item, false); err != nil {
				shellWSLog.Warn("open an address that a person accepted", "sandbox", item.Name, "error", err)
			}
		}
	}
	sandboxhub.Default.Signal()
	return &paasv1.AnswerSandboxHoldResponse{Hold: holdToProto(hold)}, nil
}

// AskSandboxHold is for the agent, when a program of a sandbox wants something.
func (service AgentService) AskSandboxHold(ctx context.Context, request *paasv1.AskSandboxHoldRequest) (*paasv1.AskSandboxHoldResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	if kind := request.GetKind(); kind != db.HoldAddress && kind != db.HoldCredential {
		return nil, invalidArgument("the kind is address or credential")
	}
	hold, err := waitHold(ctx, service.pool, node.OrganizationID, db.HoldAsk{
		SandboxID: request.GetSandboxId(), NodeID: node.ID, Kind: request.GetKind(), What: request.GetWhat(), Detail: request.GetDetail(),
	}, 20*time.Second)
	if err != nil {
		return nil, sandboxError("ask a person", err)
	}
	return &paasv1.AskSandboxHoldResponse{State: hold.State}, nil
}
