package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/apptemplates"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func (service ProjectService) ListAppTemplates(ctx context.Context, _ *paasv1.ListAppTemplatesRequest) (*paasv1.ListAppTemplatesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	_ = identity
	stored, err := apptemplates.Catalog()
	if err != nil {
		return nil, internalError("load app templates", err)
	}
	out := make([]*paasv1.AppTemplate, 0, len(stored))
	for _, tpl := range stored {
		out = append(out, templateToProto(tpl, true))
	}
	return &paasv1.ListAppTemplatesResponse{Templates: out}, nil
}

func (service ProjectService) DeployAppTemplate(ctx context.Context, request *paasv1.DeployAppTemplateRequest) (*paasv1.DeployAppTemplateResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	templateID := strings.TrimSpace(request.GetTemplateId())
	projectID := strings.TrimSpace(request.GetProjectId())
	envID := strings.TrimSpace(request.GetEnvironmentId())
	if templateID == "" || projectID == "" {
		return nil, invalidArgument("template_id and project_id are required")
	}
	tpl, err := apptemplates.ByID(templateID)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err.Error())
	}
	if err := service.ensureProjectInOrg(ctx, identity.OrganizationID, projectID); err != nil {
		return nil, err
	}
	if envID != "" {
		if err := service.ensureEnvironmentInProject(ctx, identity.OrganizationID, projectID, envID); err != nil {
			return nil, err
		}
	}
	workloadName := strings.TrimSpace(request.GetWorkloadName())
	if workloadName == "" {
		workloadName = tpl.DefaultWorkloadName
	}
	if workloadName == "" {
		workloadName = tpl.ID
	}
	// Before anything exists: a variable that the person has to write can be missing.
	env, err := tpl.EnvMap(request.GetEnvOverrides(), nil)
	if err != nil {
		return nil, invalidArgument(err.Error())
	}
	if err := db.EnsureScaleRoom(ctx, service.pool, identity.OrganizationID, projectID, "workload"); err != nil {
		return nil, invalidArgument(err.Error())
	}
	replicas, disk := int32(1), int64(0)
	if tpl.NeedsDatabase(request.GetEnvOverrides()) {
		disk = 10
	}
	cpu := db.ApproxVCPU(tpl.CPUShares)
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, projectID, db.QuotaDelta{
		AdditionalCPU:       cpu * replicas,
		AdditionalMemoryMB:  tpl.MemoryLimitMB * int64(replicas),
		AdditionalWorkloads: 1,
		AdditionalReplicas:  replicas,
		AdditionalDiskGB:    disk,
	}); err != nil {
		return nil, err
	}
	mounts := make([]db.VolumeMount, 0, len(tpl.Volumes))
	for _, volume := range tpl.Volumes {
		mounts = append(mounts, db.VolumeMount{Name: volume.Name, MountPath: volume.Path})
	}
	workload := db.Workload{
		VolumeMounts:     mounts,
		ProjectID:        projectID,
		EnvironmentID:    envID,
		Name:             workloadName,
		Runtime:          "container",
		ImageOrSource:    tpl.Image,
		SourceKind:       "image",
		Environment:      env,
		CPUShares:        tpl.CPUShares,
		MemoryLimitMB:    tpl.MemoryLimitMB,
		ContainerPort:    tpl.ContainerPort,
		ReplicaCount:     1,
		ScheduleStrategy: "spread",
		ProbeSpec:        db.ProbeSpec{Readiness: db.ProbeConfig{Type: tpl.Readiness}},
	}
	actor := db.AuditActor{UserID: identity.UserID, Email: identity.Email}
	databaseID, done := "", false
	defer func() {
		if databaseID != "" && !done { // without its app, nobody would know what it is for
			_, _ = db.DeleteManagedDatabase(context.WithoutCancel(ctx), service.pool, identity.OrganizationID, databaseID)
		}
	}()
	if tpl.NeedsDatabase(request.GetEnvOverrides()) {
		var address string
		databaseID, address, err = db.CreateDatabaseForApp(ctx, service.pool, identity.OrganizationID, &workload, tpl.Database, actor)
		if err != nil {
			if mapped := placementFailedPrecondition(err); mapped != nil {
				return nil, mapped
			}
			if errors.Is(err, db.ErrManagedOperation) || errors.Is(err, db.ErrEnvironmentInvalid) || strings.Contains(err.Error(), "NORIX_BUILD_SECRETS_KEY") {
				return nil, invalidArgument(err.Error())
			}
			return nil, internalError("create the database of the service", err)
		}
		values, err := apptemplates.DatabaseValues(address)
		if err != nil {
			return nil, internalError("read the address of the database", err)
		}
		if workload.Environment, err = tpl.EnvMap(request.GetEnvOverrides(), values); err != nil {
			return nil, invalidArgument(err.Error())
		}
	}
	created, err := db.CreateWorkload(ctx, service.pool, identity.OrganizationID, workload, actor)
	done = err == nil
	if err != nil {
		if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "NORIX_BUILD_SECRETS_KEY") || errors.Is(err, db.ErrEnvironmentInvalid) {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("create workload from template", err)
	}
	resp := &paasv1.DeployAppTemplateResponse{Workload: workloadToProto(created)}
	if service.pool == nil {
		return resp, nil
	}
	deployment, _, err := db.DeployWorkload(ctx, service.pool, identity.OrganizationID, created.ID, "", 0, created.ContainerPort, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	})
	if err != nil {
		if strings.Contains(err.Error(), "host port") || strings.Contains(err.Error(), "already allocated") || strings.Contains(err.Error(), "out of range") {
			return nil, invalidArgument(err.Error())
		}
		if mapped := placementFailedPrecondition(err); mapped != nil {
			return nil, mapped
		}
		if strings.Contains(err.Error(), "no runtime agent") {
			return resp, nil
		}
		return nil, internalError("deploy template workload", err)
	}
	NotifyDesiredChanged(deployment.NodeID)
	resp.DeploymentId = deployment.ID
	resp.DeployStatus = deployment.Status
	resp.HostPort = deployment.HostPort
	resp.AssignedNodeId = deployment.NodeID
	return resp, nil
}

func (service ProjectService) ensureProjectInOrg(ctx context.Context, organizationID, projectID string) error {
	projects, err := db.ListProjects(ctx, service.pool, organizationID)
	if err != nil {
		return internalError("list projects", err)
	}
	for _, p := range projects {
		if p.ID == projectID {
			return nil
		}
	}
	return connect.NewError(connect.CodeNotFound, "project not found")
}

func (service ProjectService) ensureEnvironmentInProject(ctx context.Context, organizationID, projectID, envID string) error {
	envs, err := db.ListEnvironments(ctx, service.pool, organizationID, projectID)
	if err != nil {
		return internalError("list environments", err)
	}
	for _, e := range envs {
		if e.ID == envID {
			return nil
		}
	}
	return invalidArgument("environment not found in project")
}

func templateToProto(tpl apptemplates.Template, maskSecrets bool) *paasv1.AppTemplate {
	env := make([]*paasv1.AppTemplateEnvVar, 0, len(tpl.Env))
	for _, e := range tpl.Env {
		val := e.Value
		if maskSecrets && e.Secret {
			val = db.MaskVariableEntry(val, true)
		}
		env = append(env, &paasv1.AppTemplateEnvVar{
			Key:         e.Key,
			Value:       val,
			Secret:      e.Secret,
			Description: e.Description,
			Required:    e.Required, FromDatabase: e.FromDatabase(),
		})
	}
	return &paasv1.AppTemplate{
		Id:                  tpl.ID,
		Name:                tpl.Name,
		Description:         tpl.Description,
		Category:            tpl.Category,
		Image:               tpl.Image,
		ContainerPort:       tpl.ContainerPort,
		CpuShares:           tpl.CPUShares,
		MemoryLimitMb:       tpl.MemoryLimitMB,
		DefaultWorkloadName: tpl.DefaultWorkloadName,
		Env:                 env,
		Notes:               tpl.Notes,
		Database:            tpl.Database,
	}
}
