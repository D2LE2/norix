package api

import (
	"slices"
	"strings"
	"testing"

	_ "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// Every method of the API, so that a new one that a read-only token can call is a decision (#352).
func TestWhatAReadOnlyTokenCanCall(t *testing.T) {
	var allowed []string
	protoregistry.GlobalFiles.RangeFilesByPackage("v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				name := string(service.Name()) + "/" + string(service.Methods().Get(j).Name())
				if isReadProcedure("/v1." + name) {
					allowed = append(allowed, name)
				}
			}
		}
		return true
	})
	slices.Sort(allowed)
	want := strings.Fields(`
		AgentService/GetNetworkStatus
		AgentService/GetNodeImageCleanup
		AgentService/GetNodeShellFeatures
		AgentService/ListEgressPolicies
		AgentService/ListNodeImageCleanups
		AgentService/ListNodes
		AuditService/ListAuditEvents
		AuditService/ListAuditSinks
		AuthService/GetBootstrapStatus
		AuthService/GetCurrentUser
		AuthService/ListPersonalAccessTokens
		DatabaseService/GetManagedDatabase
		DatabaseService/ListManagedDatabases
		JobService/GetJob
		JobService/GetJobRun
		JobService/GetJobTimes
		JobService/ListJobRuns
		JobService/ListJobs
		MetricsService/GetClusterMetrics
		MetricsService/ListAlerts
		MetricsService/ListLogDrains
		MetricsService/QueryLogs
		MetricsService/StreamLogs
		PreviewService/ListPreviews
		ProjectService/ListAppTemplates
		ProjectService/ListEnvironmentSharedVariables
		ProjectService/ListEnvironments
		ProjectService/ListNotificationChannels
		ProjectService/ListProjectSharedVariables
		ProjectService/ListProjects
		SandboxService/GetSandbox
		SandboxService/GetSandboxBatch
		SandboxService/GetSandboxDiff
		SandboxService/GetSandboxLimits
		SandboxService/GetSandboxMetrics
		SandboxService/GetSandboxPlace
		SandboxService/GetSandboxRecording
		SandboxService/GetSandboxScreen
		SandboxService/GetSandboxTemplate
		SandboxService/ListSandboxAgents
		SandboxService/ListSandboxApprovals
		SandboxService/ListSandboxBatches
		SandboxService/ListSandboxCheckpoints
		SandboxService/ListSandboxDestinations
		SandboxService/ListSandboxEvents
		SandboxService/ListSandboxFiles
		SandboxService/ListSandboxHolds
		SandboxService/ListSandboxKits
		SandboxService/ListSandboxModelUsage
		SandboxService/ListSandboxModels
		SandboxService/ListSandboxPolicies
		SandboxService/ListSandboxPools
		SandboxService/ListSandboxProcesses
		SandboxService/ListSandboxRecordings
		SandboxService/ListSandboxRuns
		SandboxService/ListSandboxSessions
		SandboxService/ListSandboxSnapshots
		SandboxService/ListSandboxTemplates
		SandboxService/ListSandboxTriggers
		SandboxService/ListSandboxUsage
		SandboxService/ListSandboxVolumes
		SandboxService/ListSandboxes
		SandboxService/WatchSandboxEvents
		TeamService/GetSharedVariableUsageStats
		TeamService/GetTeamUsage
		TeamService/ListOrganizationSharedVariables
		TeamService/ListSSOProviders
		TeamService/ListSecretStores
		TeamService/ListTeamMembers
		TeamService/ListTeamSharedVariables
		TeamService/ListTeams
		WasmService/ListWasmFunctions
		WorkloadService/GetBuildLogs
		WorkloadService/GetComposeStack
		WorkloadService/GetWorkloadIdentity
		WorkloadService/GetWorkloadLogs
		WorkloadService/ListApplicationSharedVariables
		WorkloadService/ListBuilds
		WorkloadService/ListComposeStacks
		WorkloadService/ListDomains
		WorkloadService/ListSharedVariableCatalog
		WorkloadService/ListWorkloadReleases
		WorkloadService/ListWorkloadVariableRefs
		WorkloadService/ListWorkloadVolumeBackups
		WorkloadService/ListWorkloads
	`)
	if !slices.Equal(allowed, want) {
		t.Fatalf("a read-only token can call:\n%s", strings.Join(allowed, "\n"))
	}
}
