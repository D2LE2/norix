package api

import (
	"context"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func credentialsToProto(all []db.SandboxCredential) (out []*paasv1.SandboxCredential) {
	for _, it := range all {
		out = append(out, &paasv1.SandboxCredential{Host: it.Host, Header: it.Header, Allow: it.Allow})
	}
	return out
}

func credentialsFromProto(all []*paasv1.SandboxCredential) (out []db.SandboxCredential) {
	for _, it := range all {
		out = append(out, db.SandboxCredential{Host: it.GetHost(), Header: it.GetHeader(), Value: it.GetValue(), Allow: it.GetAllow()})
	}
	return out
}

// externalCredentials reads the values that are in a secret store (#483).
func (service SandboxService) externalCredentials(ctx context.Context, org, projectID string, all []db.SandboxCredential) error {
	values := map[string]string{}
	for _, it := range all {
		values[it.Host] = it.Value
	}
	filled, err := db.SandboxExternalSecrets(ctx, service.pool, org, projectID, nil, values)
	for i := range all {
		all[i].Value = filled[all[i].Host]
	}
	return err
}

func (service SandboxService) SetSandboxCredentials(ctx context.Context, request *paasv1.SetSandboxCredentialsRequest) (*paasv1.SetSandboxCredentialsResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org, all := identity.OrganizationID, credentialsFromProto(request.GetCredentials())
	item, err := db.GetSandbox(ctx, service.pool, org, request.GetId())
	if err == nil {
		item.Credentials = all
		err = service.checkPolicy(ctx, identity, item)
	}
	if err == nil {
		err = db.CheckSandboxNetwork(ctx, service.pool, org, item)
	}
	if err == nil {
		err = service.externalCredentials(ctx, org, item.ProjectID, all)
	}
	if err == nil {
		item, err = db.SetSandboxCredentials(ctx, service.pool, org, item.ID, all)
	}
	if err != nil {
		return nil, sandboxError("change the credentials of a sandbox", err)
	}
	hosts := []string{}
	for _, it := range item.Credentials {
		hosts = append(hosts, it.Host)
	}
	service.audit(ctx, identity, "credentials", item, map[string]string{"hosts": strings.Join(hosts, " ")})
	tellSandboxNode(ctx, service.pool, org, item.NodeID)
	if item.State == db.SandboxRunning {
		if err := applySandboxEgress(ctx, service.pool, item, true); err != nil {
			return nil, sandboxError("change the credentials of a sandbox", err)
		}
	}
	return &paasv1.SetSandboxCredentialsResponse{Sandbox: sandboxToProto(item)}, nil
}
