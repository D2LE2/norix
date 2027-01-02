package api

import (
	"context"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// checkPolicy is for a sandbox that is complete: with its isolation, its template and its internet.
func (service SandboxService) checkPolicy(ctx context.Context, identity auth.SessionIdentity, item db.Sandbox) error {
	ask := db.SandboxAsk{ProjectID: item.ProjectID, Template: item.Template, Isolation: item.Isolation, EgressMode: item.EgressMode, EgressAllow: append([]string{}, item.EgressAllow...), DoNotAsk: item.DoNotAsk}
	for _, credential := range item.Credentials {
		ask.EgressAllow = append(ask.EgressAllow, db.CredentialName(credential.Host))
	}
	return db.CheckSandboxPolicy(ctx, service.pool, identity.OrganizationID, ask, db.AuditActor{UserID: identity.UserID, Email: identity.Email})
}

func policyToProto(p db.SandboxPolicy) *paasv1.SandboxPolicy {
	return &paasv1.SandboxPolicy{ProjectId: p.ProjectID, Isolation: p.Isolation, Templates: p.Templates, EgressMode: p.EgressMode, EgressAllow: p.EgressAllow, Approvals: p.Approvals, Holds: holdRulesToProto(p.Holds), Record: p.Record}
}

func (service SandboxService) ListSandboxPolicies(ctx context.Context, _ *paasv1.ListSandboxPoliciesRequest) (*paasv1.ListSandboxPoliciesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	all, err := db.ListSandboxPolicies(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, sandboxError("list the rules", err)
	}
	out := &paasv1.ListSandboxPoliciesResponse{}
	for _, p := range all {
		out.Policies = append(out.Policies, policyToProto(p))
	}
	return out, nil
}

// owner is who writes the rules: the others are under them.
func (service SandboxService) owner(ctx context.Context) (auth.SessionIdentity, error) {
	identity, err := service.mutator(ctx)
	if err == nil {
		err = requireOwner(identity)
	}
	return identity, err
}

func (service SandboxService) SetSandboxPolicy(ctx context.Context, request *paasv1.SetSandboxPolicyRequest) (*paasv1.SetSandboxPolicyResponse, error) {
	identity, err := service.owner(ctx)
	if err != nil {
		return nil, err
	}
	asked := request.GetPolicy()
	if asked.GetProjectId() != "" {
		// It has to be one of this organization.
		if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, asked.GetProjectId(), db.QuotaDelta{}); err != nil {
			return nil, err
		}
	}
	saved, err := db.SetSandboxPolicy(ctx, service.pool, identity.OrganizationID, db.SandboxPolicy{
		ProjectID: asked.GetProjectId(), Isolation: asked.GetIsolation(), Templates: asked.GetTemplates(), EgressMode: asked.GetEgressMode(), EgressAllow: asked.GetEgressAllow(), Approvals: asked.GetApprovals(), Holds: holdRulesFromProto(asked.GetHolds()), Record: asked.Record,
	}, identity.Token, db.AuditActor{UserID: identity.UserID, Email: identity.Email})
	if err != nil {
		return nil, sandboxError("change the rules", err)
	}
	// What waits for a person is for the sandboxes that run too. Only to its own nodes: for another one, this list is
	// empty, and an empty list removes everything.
	nodes, err := db.NodesWithSandboxes(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, sandboxError("change the rules", err)
	}
	for _, node := range nodes {
		tellSandboxNode(ctx, service.pool, identity.OrganizationID, node)
	}
	return &paasv1.SetSandboxPolicyResponse{Policy: policyToProto(saved)}, nil
}

func (service SandboxService) ListSandboxApprovals(ctx context.Context, _ *paasv1.ListSandboxApprovalsRequest) (*paasv1.ListSandboxApprovalsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	all, err := db.ListSandboxApprovals(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, sandboxError("list the requests", err)
	}
	out := &paasv1.ListSandboxApprovalsResponse{}
	for _, it := range all {
		out.Approvals = append(out.Approvals, &paasv1.SandboxApproval{Id: it.ID, ProjectId: it.ProjectID, Email: it.Email, Wants: it.Wants, State: it.State, AnsweredBy: it.AnsweredBy, CreatedAt: it.CreatedAt.Unix(), Until: it.Until.Unix()})
	}
	return out, nil
}

func (service SandboxService) AnswerSandboxApproval(ctx context.Context, request *paasv1.AnswerSandboxApprovalRequest) (*paasv1.AnswerSandboxApprovalResponse, error) {
	identity, err := service.owner(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.AnswerSandboxApproval(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetApprove(), db.AuditActor{UserID: identity.UserID, Email: identity.Email}); err != nil {
		return nil, sandboxError("answer a request", err)
	}
	return &paasv1.AnswerSandboxApprovalResponse{}, nil
}
