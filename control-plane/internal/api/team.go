package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TeamService struct {
	pool     *pgxpool.Pool
	attempts *RateLimiter
}

func NewTeamService(pool *pgxpool.Pool) TeamService {
	return TeamService{pool: pool, attempts: newAuthAttempts()}
}

func teamToProto(item db.Team) *paasv1.Team {
	return &paasv1.Team{
		Id:        item.ID,
		Name:      item.Name,
		Slug:      item.Slug,
		IsDefault: item.IsDefault,
	}
}

func quotaToProto(item db.TeamQuota) *paasv1.TeamQuota {
	return &paasv1.TeamQuota{
		TeamId:       item.TeamID,
		MaxCpu:       item.MaxCPU,
		MaxMemoryMb:  item.MaxMemoryMB,
		MaxDiskGb:    item.MaxDiskGB,
		MaxSandboxes: item.MaxSandboxes,
		MaxPreviews:  item.MaxPreviews,
		MaxWorkloads: item.MaxWorkloads,
		MaxReplicas:  item.MaxReplicas,
	}
}

func usageToProto(item db.TeamUsageSnapshot) *paasv1.TeamUsage {
	return &paasv1.TeamUsage{
		TeamId:        item.TeamID,
		CpuUsed:       item.CPUUsed,
		MemoryMbUsed:  item.MemoryMBUsed,
		DiskGbUsed:    item.DiskGBUsed,
		SandboxesUsed: item.SandboxesUsed,
		PreviewsUsed:  item.PreviewsUsed,
		WorkloadsUsed: item.WorkloadsUsed,
		ReplicasUsed:  item.ReplicasUsed,
	}
}

func (service TeamService) ListTeams(ctx context.Context, _ *paasv1.ListTeamsRequest) (*paasv1.ListTeamsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListTeams(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, internalError("list teams", err)
	}
	out := make([]*paasv1.Team, 0, len(items))
	for _, item := range items {
		out = append(out, teamToProto(item))
	}
	return &paasv1.ListTeamsResponse{Teams: out}, nil
}

func (service TeamService) CreateTeam(ctx context.Context, request *paasv1.CreateTeamRequest) (*paasv1.CreateTeamResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	item, err := db.CreateTeam(ctx, service.pool, identity.OrganizationID, request.GetName(), request.GetSlug())
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("create team", err)
	}
	return &paasv1.CreateTeamResponse{Team: teamToProto(item)}, nil
}

func (service TeamService) AddTeamMember(ctx context.Context, request *paasv1.AddTeamMemberRequest) (*paasv1.AddTeamMemberResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	member, err := db.AddTeamMember(ctx, service.pool, identity.OrganizationID, request.GetTeamId(), request.GetUserEmail(), request.GetRole())
	if err != nil {
		if errors.Is(err, db.ErrPersonNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err.Error()+": invite them first")
		}
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("add team member", err)
	}
	return &paasv1.AddTeamMemberResponse{Member: &paasv1.TeamMember{
		UserId: member.UserID,
		Email:  member.Email,
		Name:   member.Name,
		Role:   member.Role,
	}}, nil
}

func teamMemberToProto(item db.TeamMember) *paasv1.TeamMember {
	return &paasv1.TeamMember{
		UserId: item.UserID,
		Email:  item.Email,
		Name:   item.Name,
		Role:   item.Role,
	}
}

func (service TeamService) ListTeamMembers(ctx context.Context, request *paasv1.ListTeamMembersRequest) (*paasv1.ListTeamMembersResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	teamID := strings.TrimSpace(request.GetTeamId())
	if teamID == "" {
		return nil, invalidArgument("team_id is required")
	}
	items, err := db.ListTeamMembers(ctx, service.pool, identity.OrganizationID, teamID)
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("list team members", err)
	}
	out := make([]*paasv1.TeamMember, 0, len(items))
	for _, item := range items {
		out = append(out, teamMemberToProto(item))
	}
	return &paasv1.ListTeamMembersResponse{Members: out}, nil
}

func (service TeamService) SetTeamQuota(ctx context.Context, request *paasv1.SetTeamQuotaRequest) (*paasv1.SetTeamQuotaResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	q := request.GetQuota()
	if q == nil || q.GetTeamId() == "" {
		return nil, invalidArgument("team quota is required")
	}
	if min(int64(q.GetMaxCpu()), q.GetMaxMemoryMb(), q.GetMaxDiskGb(), int64(q.GetMaxSandboxes()), int64(q.GetMaxPreviews()),
		int64(q.GetMaxWorkloads()), int64(q.GetMaxReplicas())) < 0 {
		return nil, invalidArgument("a limit cannot be negative; 0 means no limit")
	}
	stored, err := db.SetTeamQuota(ctx, service.pool, identity.OrganizationID, db.TeamQuota{
		TeamID:       q.GetTeamId(),
		MaxCPU:       q.GetMaxCpu(),
		MaxMemoryMB:  q.GetMaxMemoryMb(),
		MaxDiskGB:    q.GetMaxDiskGb(),
		MaxSandboxes: q.GetMaxSandboxes(),
		MaxPreviews:  q.GetMaxPreviews(),
		MaxWorkloads: q.GetMaxWorkloads(),
		MaxReplicas:  q.GetMaxReplicas(),
	})
	if err != nil {
		return nil, internalError("set team quota", err)
	}
	return &paasv1.SetTeamQuotaResponse{Quota: quotaToProto(stored)}, nil
}

func (service TeamService) GetTeamUsage(ctx context.Context, request *paasv1.GetTeamUsageRequest) (*paasv1.GetTeamUsageResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	teamID := strings.TrimSpace(request.GetTeamId())
	if teamID == "" {
		var err error
		teamID, err = db.DefaultTeamID(ctx, service.pool, identity.OrganizationID)
		if err != nil {
			return nil, internalError("default team", err)
		}
	}
	usage, err := db.ComputeTeamUsage(ctx, service.pool, identity.OrganizationID, teamID)
	if err != nil {
		return nil, internalError("team usage", err)
	}
	quota, err := db.GetTeamQuota(ctx, service.pool, identity.OrganizationID, teamID)
	if err != nil {
		return nil, internalError("team quota", err)
	}
	return &paasv1.GetTeamUsageResponse{Usage: usageToProto(usage), Quota: quotaToProto(quota)}, nil
}

func (service TeamService) ListSSOProviders(ctx context.Context, _ *paasv1.ListSSOProvidersRequest) (*paasv1.ListSSOProvidersResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSSOProviders(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, internalError("list sso providers", err)
	}
	out := make([]*paasv1.SSOProvider, 0, len(items))
	for _, item := range items {
		out = append(out, ssoProviderToProto(item))
	}
	return &paasv1.ListSSOProvidersResponse{Providers: out}, nil
}

func ssoProviderToProto(item db.SSOProvider) *paasv1.SSOProvider {
	meta := map[string]string{}
	for k, v := range item.Metadata {
		if k == "idp_metadata_xml" {
			continue
		}
		meta[k] = v
	}
	return &paasv1.SSOProvider{
		Id:        item.ID,
		Name:      item.Name,
		Kind:      item.Kind,
		IssuerUrl: item.IssuerURL,
		ClientId:  item.ClientID,
		Enabled:   item.Enabled,
		Metadata:  meta,
	}
}

func (service TeamService) UpsertSSOProvider(ctx context.Context, request *paasv1.UpsertSSOProviderRequest) (*paasv1.UpsertSSOProviderResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requirePerson(identity); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	p := request.GetProvider()
	if p == nil {
		return nil, invalidArgument("provider is required")
	}
	stored, err := db.UpsertSSOProvider(ctx, service.pool, identity.OrganizationID, db.SSOProvider{
		ID:        p.GetId(),
		Name:      p.GetName(),
		Kind:      p.GetKind(),
		IssuerURL: p.GetIssuerUrl(),
		ClientID:  p.GetClientId(),
		Enabled:   p.GetEnabled(),
		Metadata:  p.GetMetadata(),
	}, request.GetClientSecret(), db.AuditActor{UserID: identity.UserID, Email: identity.Email})
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "must be") ||
			strings.Contains(msg, "metadata") || strings.Contains(msg, "parse idp") ||
			strings.Contains(msg, "rejected") {
			return nil, invalidArgument(msg)
		}
		return nil, internalError("upsert sso provider", err)
	}
	return &paasv1.UpsertSSOProviderResponse{Provider: ssoProviderToProto(stored)}, nil
}

func (service TeamService) EnableTOTP(ctx context.Context, request *paasv1.EnableTOTPRequest) (*paasv1.EnableTOTPResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requirePerson(identity); err != nil {
		return nil, err
	}
	if err := service.attempts.startAttempt(identity.UserID); err != nil {
		return nil, err
	}
	enroll, err := db.EnableTOTP(ctx, service.pool, identity.OrganizationID, identity.UserID, identity.Email, request.GetCurrentCode())
	if err != nil {
		return nil, service.totpError(identity.UserID, "enable totp", err)
	}
	service.attempts.refund(identity.UserID)
	return &paasv1.EnableTOTPResponse{Secret: enroll.Secret, OtpauthUrl: enroll.OTPAUTHURL}, nil
}

func (service TeamService) VerifyTOTP(ctx context.Context, request *paasv1.VerifyTOTPRequest) (*paasv1.VerifyTOTPResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requirePerson(identity); err != nil {
		return nil, err
	}
	actor := db.AuditActor{UserID: identity.UserID, Email: identity.Email}
	if err := service.attempts.startAttempt(identity.UserID); err != nil {
		return nil, err
	}
	if err := db.VerifyTOTP(ctx, service.pool, identity.OrganizationID, identity.UserID, request.GetCode(), actor); err != nil {
		return nil, service.totpError(identity.UserID, "verify totp", err)
	}
	service.attempts.forgive(identity.UserID)
	return &paasv1.VerifyTOTPResponse{Verified: true}, nil
}

// totpError leaves the attempt counted only when the code was wrong.
func (service TeamService) totpError(userID, action string, err error) error {
	if !errors.Is(err, db.ErrTOTPInvalidCode) {
		service.attempts.refund(userID)
	}
	switch {
	case errors.Is(err, db.ErrTOTPCodeRequired):
		return connect.NewError(connect.CodeFailedPrecondition, "TOTP_CODE_REQUIRED: "+err.Error())
	case errors.Is(err, db.ErrTOTPInvalidCode), errors.Is(err, db.ErrTOTPNotStarted):
		return invalidArgument(err.Error())
	}
	return internalError(action, err)
}

func sharedVariableToProto(entry db.SharedVariableEntry) *paasv1.SharedVariableEntry {
	masked := db.SharedVariableEntryForAPI(entry)
	return &paasv1.SharedVariableEntry{
		Key:      masked.Key,
		Value:    masked.Value,
		IsSecret: masked.IsSecret,
	}
}

func (service TeamService) ListOrganizationSharedVariables(
	ctx context.Context,
	_ *paasv1.ListOrganizationSharedVariablesRequest,
) (*paasv1.ListOrganizationSharedVariablesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListOrganizationSharedVariables(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, internalError("list organization shared variables", err)
	}
	out := make([]*paasv1.SharedVariableEntry, 0, len(items))
	for _, item := range items {
		out = append(out, sharedVariableToProto(item))
	}
	return &paasv1.ListOrganizationSharedVariablesResponse{Entries: out}, nil
}

func (service TeamService) UpsertOrganizationSharedVariable(
	ctx context.Context,
	request *paasv1.UpsertOrganizationSharedVariableRequest,
) (*paasv1.UpsertOrganizationSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	stored, err := db.UpsertOrganizationSharedVariable(
		ctx,
		service.pool,
		identity.OrganizationID,
		request.GetKey(),
		request.GetValue(),
		request.GetIsSecret(),
	)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "required") {
			return nil, invalidArgument(msg)
		}
		return nil, internalError("upsert organization shared variable", err)
	}
	return &paasv1.UpsertOrganizationSharedVariableResponse{Entry: sharedVariableToProto(stored)}, nil
}

func (service TeamService) DeleteOrganizationSharedVariable(
	ctx context.Context,
	request *paasv1.DeleteOrganizationSharedVariableRequest,
) (*paasv1.DeleteOrganizationSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	err := db.DeleteOrganizationSharedVariable(ctx, service.pool, identity.OrganizationID, request.GetKey())
	if err != nil {
		if errors.Is(err, db.ErrSharedVariableNotFound) {
			return nil, invalidArgument("key not found")
		}
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("delete organization shared variable", err)
	}
	return &paasv1.DeleteOrganizationSharedVariableResponse{}, nil
}

func requireTeamSharedVarMutator(ctx context.Context, service TeamService, identity auth.SessionIdentity, teamID string) error {
	if err := requireMutator(identity); err == nil {
		return nil
	}
	role, err := db.TeamMemberRole(ctx, service.pool, identity.OrganizationID, teamID, identity.UserID)
	if err != nil {
		return internalError("team member role", err)
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner", "admin":
		return nil
	default:
		return connect.NewError(connect.CodePermissionDenied, "org owner/admin or team owner/admin required")
	}
}

func (service TeamService) ListTeamSharedVariables(
	ctx context.Context,
	request *paasv1.ListTeamSharedVariablesRequest,
) (*paasv1.ListTeamSharedVariablesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	teamID := strings.TrimSpace(request.GetTeamId())
	if teamID == "" {
		return nil, invalidArgument("team_id is required")
	}
	items, err := db.ListTeamSharedVariables(ctx, service.pool, identity.OrganizationID, teamID)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "team not found") || strings.Contains(msg, "team_id") {
			return nil, invalidArgument(msg)
		}
		return nil, internalError("list team shared variables", err)
	}
	out := make([]*paasv1.SharedVariableEntry, 0, len(items))
	for _, item := range items {
		out = append(out, sharedVariableToProto(item))
	}
	return &paasv1.ListTeamSharedVariablesResponse{Entries: out}, nil
}

func (service TeamService) UpsertTeamSharedVariable(
	ctx context.Context,
	request *paasv1.UpsertTeamSharedVariableRequest,
) (*paasv1.UpsertTeamSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	teamID := strings.TrimSpace(request.GetTeamId())
	if teamID == "" {
		return nil, invalidArgument("team_id is required")
	}
	if err := requireTeamSharedVarMutator(ctx, service, identity, teamID); err != nil {
		return nil, err
	}
	stored, err := db.UpsertTeamSharedVariable(
		ctx,
		service.pool,
		identity.OrganizationID,
		teamID,
		request.GetKey(),
		request.GetValue(),
		request.GetIsSecret(),
	)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "team not found") || strings.Contains(msg, "team_id") {
			return nil, invalidArgument(msg)
		}
		return nil, internalError("upsert team shared variable", err)
	}
	return &paasv1.UpsertTeamSharedVariableResponse{Entry: sharedVariableToProto(stored)}, nil
}

func (service TeamService) DeleteTeamSharedVariable(
	ctx context.Context,
	request *paasv1.DeleteTeamSharedVariableRequest,
) (*paasv1.DeleteTeamSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	teamID := strings.TrimSpace(request.GetTeamId())
	if teamID == "" {
		return nil, invalidArgument("team_id is required")
	}
	if err := requireTeamSharedVarMutator(ctx, service, identity, teamID); err != nil {
		return nil, err
	}
	err := db.DeleteTeamSharedVariable(ctx, service.pool, identity.OrganizationID, teamID, request.GetKey())
	if err != nil {
		if errors.Is(err, db.ErrSharedVariableNotFound) {
			return nil, invalidArgument("key not found")
		}
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "team not found") || strings.Contains(msg, "team_id") {
			return nil, invalidArgument(msg)
		}
		return nil, internalError("delete team shared variable", err)
	}
	return &paasv1.DeleteTeamSharedVariableResponse{}, nil
}

func (service TeamService) GetSharedVariableUsageStats(
	ctx context.Context,
	_ *paasv1.GetSharedVariableUsageStatsRequest,
) (*paasv1.GetSharedVariableUsageStatsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	stats, err := db.GetSharedVariableUsageStats(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, internalError("get shared variable usage stats", err)
	}
	top := make([]*paasv1.SharedVariableKeyUsage, 0, len(stats.TopKeysByRefCount))
	for _, item := range stats.TopKeysByRefCount {
		top = append(top, &paasv1.SharedVariableKeyUsage{
			StoreId:   item.StoreID,
			ScopeType: string(item.ScopeType),
			Key:       item.Key,
			RefCount:  item.RefCount,
			IsSecret:  item.IsSecret,
		})
	}
	unused := make([]*paasv1.SharedVariableCatalogStatItem, 0, len(stats.UnusedSharedKeys))
	for _, item := range stats.UnusedSharedKeys {
		unused = append(unused, &paasv1.SharedVariableCatalogStatItem{
			StoreId:   item.StoreID,
			ScopeType: string(item.ScopeType),
			ScopeId:   item.ScopeID,
			Key:       item.Key,
			IsSecret:  item.IsSecret,
		})
	}
	return &paasv1.GetSharedVariableUsageStatsResponse{
		KeysByScope:       stats.KeysByScope,
		TotalKeys:         stats.TotalKeys,
		TotalRefs:         stats.TotalRefs,
		AppsWithRefs:      stats.AppsWithRefs,
		TopKeysByRefCount: top,
		UnusedSharedKeys:  unused,
	}, nil
}
