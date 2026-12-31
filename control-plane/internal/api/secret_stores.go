package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/externalsecrets"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func secretStoreFailure(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrSecretStoreNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, db.ErrSecretStore):
		return invalidArgument(err.Error())
	default:
		return internalError(operation, err)
	}
}

func secretStoreToProto(s db.SecretStore) *paasv1.SecretStore {
	return &paasv1.SecretStore{Id: s.ID, Name: s.Name, ProjectId: s.ProjectID, Kind: s.Kind, Target: s.Target}
}

func (service TeamService) ListSecretStores(ctx context.Context, request *paasv1.ListSecretStoresRequest) (*paasv1.ListSecretStoresResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	stores, err := db.ListSecretStores(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, secretStoreFailure("list the secret stores", err)
	}
	var apps map[string][]db.SecretStoreApp
	if request.GetWithApps() {
		if err := requireMutator(identity); err != nil {
			return nil, err
		}
		if apps, err = db.AppsOfSecretStores(ctx, service.pool, identity.OrganizationID); err != nil {
			return nil, secretStoreFailure("look for apps of the secret stores", err)
		}
	}
	out := &paasv1.ListSecretStoresResponse{}
	for _, store := range stores {
		item := secretStoreToProto(store)
		for _, app := range apps[store.Name] {
			item.Apps = append(item.Apps, &paasv1.SecretStoreApp{Id: app.ID, Name: app.Name, ProjectId: app.ProjectID, Secrets: app.Secrets})
		}
		out.Stores = append(out.Stores, item)
	}
	return out, nil
}

func (service TeamService) SaveSecretStore(ctx context.Context, request *paasv1.SaveSecretStoreRequest) (*paasv1.SaveSecretStoreResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	store, err := db.SaveSecretStore(ctx, service.pool, identity.OrganizationID, db.SecretStore{
		Name: request.GetStore().GetName(), ProjectID: request.GetStore().GetProjectId(), Kind: request.GetStore().GetKind(),
		Config: externalsecrets.Config{
			Address: request.GetAddress(), Namespace: request.GetNamespace(), RoleID: request.GetRoleId(), SecretID: request.GetSecretId(),
			JWTRole: request.GetJwtRole(), JWTAudience: request.GetJwtAudience(),
			Region: request.GetRegion(), AccessKeyID: request.GetAccessKeyId(), SecretAccessKey: request.GetSecretAccessKey(),
		},
	}, request.GetCheck(), actorOf(identity))
	if err != nil {
		return nil, secretStoreFailure("save the secret store", err)
	}
	return &paasv1.SaveSecretStoreResponse{Store: secretStoreToProto(store)}, nil
}

func (service TeamService) DeleteSecretStore(ctx context.Context, request *paasv1.DeleteSecretStoreRequest) (*paasv1.DeleteSecretStoreResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if !request.GetForce() {
		stores, err := db.AppsOfSecretStores(ctx, service.pool, identity.OrganizationID)
		if err != nil {
			return nil, secretStoreFailure("look for apps of the secret store", err)
		}
		if apps := stores[request.GetName()]; len(apps) > 0 {
			var names []string
			for _, app := range apps {
				names = append(names, app.Name)
			}
			return nil, failedPrecondition("some apps use it, and their next deploy would fail: " + strings.Join(names, ", "))
		}
	}
	if err := db.DeleteSecretStore(ctx, service.pool, identity.OrganizationID, request.GetName(), actorOf(identity)); err != nil {
		return nil, secretStoreFailure("delete the secret store", err)
	}
	return &paasv1.DeleteSecretStoreResponse{}, nil
}

func (service TeamService) CheckSecretStore(ctx context.Context, request *paasv1.CheckSecretStoreRequest) (*paasv1.CheckSecretStoreResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.CheckSecretStore(ctx, service.pool, identity.OrganizationID, request.GetName(), request.GetPath(), request.GetKey()); err != nil {
		return nil, secretStoreFailure("check the secret store", err)
	}
	return &paasv1.CheckSecretStoreResponse{}, nil
}

func (service TeamService) RedeploySecretStoreApps(ctx context.Context, request *paasv1.RedeploySecretStoreAppsRequest) (*paasv1.RedeploySecretStoreAppsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	stores, err := db.AppsOfSecretStores(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, secretStoreFailure("look for apps of the secret store", err)
	}
	out := &paasv1.RedeploySecretStoreAppsResponse{}
	for _, app := range stores[request.GetName()] {
		if app.Status == "stopped" || app.Status == "pending" {
			continue // it gets them when somebody deploys it
		}
		deployment, _, err := db.DeployWorkload(ctx, service.pool, identity.OrganizationID, app.ID, "", 0, app.ContainerPort, actorOf(identity))
		if err != nil {
			reason := "Norix could not deploy it"
			if mapped := placementFailedPrecondition(err); mapped != nil {
				reason = err.Error()
			}
			out.Failed = append(out.Failed, app.Name+": "+reason)
			continue
		}
		NotifyDesiredChanged(deployment.NodeID)
		out.Deployed = append(out.Deployed, app.Name)
	}
	return out, nil
}
