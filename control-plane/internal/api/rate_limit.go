package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
)

const publicRateLimitWindow = time.Minute
const authenticatedMutateLimit = 120

type bucket struct {
	count    int
	refillAt time.Time
}

type RateLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	nextSweep time.Time
	buckets   map[string]*bucket
}

// maxRateLimitBuckets bounds the memory of a limiter: anyone can send new keys.
const maxRateLimitBuckets = 50_000

func NewRateLimiter(limit int) *RateLimiter {
	return newRateLimiter(limit, publicRateLimitWindow)
}

func newRateLimiter(limit int, window time.Duration) *RateLimiter {
	if limit < 1 {
		limit = 10
	}
	return &RateLimiter{limit: limit, window: window, buckets: make(map[string]*bucket)}
}

func (limiter *RateLimiter) Interceptor() connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if isPublicProtectedProcedure(spec.Procedure) {
				callInfo, ok := connect.CallInfoForServerContext(ctx)
				if !ok {
					return next(ctx, spec, stream)
				}
				address := clientAddress(callInfo.PeerAddr, callInfo.RequestHeader().Values("X-Forwarded-For"), trustedProxies())
				key := spec.Procedure + " " + addressGroup(address)
				if !limiter.allow(key, limiter.limit) {
					return connect.NewError(connect.CodeResourceExhausted, "too many login or bootstrap attempts")
				}
			}
			if isAuthenticatedMutateProcedure(spec.Procedure) {
				callInfo, ok := connect.CallInfoForServerContext(ctx)
				if ok {
					authHeader := callInfo.RequestHeader().Get("Authorization")
					if strings.HasPrefix(authHeader, "Bearer ") {
						token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
						sum := sha256.Sum256([]byte(token))
						key := "session:" + hex.EncodeToString(sum[:8])
						if !limiter.allow(key, authenticatedMutateLimit) {
							return connect.NewError(connect.CodeResourceExhausted, "API token rate limit exceeded; retry shortly")
						}
					}
				}
			}
			return next(ctx, spec, stream)
		}
	}
}

func (limiter *RateLimiter) allow(key string, limit int) bool {
	if limit < 1 {
		limit = limiter.limit
	}
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	now := time.Now()
	if now.After(limiter.nextSweep) {
		for name, old := range limiter.buckets {
			if now.After(old.refillAt) {
				delete(limiter.buckets, name)
			}
		}
		limiter.nextSweep = now.Add(limiter.window)
	}
	current := limiter.buckets[key]
	if current == nil || now.After(current.refillAt) {
		if current == nil && len(limiter.buckets) >= maxRateLimitBuckets {
			for name := range limiter.buckets { // any one: map order is random
				delete(limiter.buckets, name)
				break
			}
		}
		limiter.buckets[key] = &bucket{count: 1, refillAt: now.Add(limiter.window)}
		return true
	}
	if current.count >= limit {
		return false
	}
	current.count++
	return true
}

func isAuthenticatedMutateProcedure(procedure string) bool {
	switch procedure {
	case "/v1.ProjectService/CreateProject",
		"/v1.ProjectService/DeleteProject",
		"/v1.ProjectService/UpsertNotificationChannel",
		"/v1.ProjectService/DeleteNotificationChannel",
		"/v1.ProjectService/TestNotificationChannel",
		"/v1.ProjectService/UpsertProjectSharedVariable",
		"/v1.ProjectService/DeleteProjectSharedVariable",
		"/v1.ProjectService/UpsertEnvironmentSharedVariable",
		"/v1.ProjectService/DeleteEnvironmentSharedVariable",
		"/v1.WorkloadService/CreateWorkload",
		"/v1.WorkloadService/DuplicateWorkload",
		"/v1.WorkloadService/UpdateWorkload",
		"/v1.WorkloadService/DeleteWorkload",
		"/v1.WorkloadService/StopWorkload",
		"/v1.WorkloadService/CreateComposeStack",
		"/v1.WorkloadService/UpdateComposeStack",
		"/v1.WorkloadService/ComposeStackAction",
		"/v1.WorkloadService/Deploy",
		"/v1.WorkloadService/DeployWorkload",
		"/v1.WorkloadService/CreateBuild",
		"/v1.WorkloadService/AssignDomain",
		"/v1.WorkloadService/UnassignDomain",
		"/v1.WorkloadService/BackupWorkloadVolume",
		"/v1.WorkloadService/DeleteWorkloadVolume",
		"/v1.WorkloadService/RestoreWorkloadVolume",
		"/v1.WorkloadService/SetWorkloadVolumeBackups",
		"/v1.WorkloadService/DeleteWorkloadVolumeBackup",
		"/v1.JobService/CreateJob",
		"/v1.JobService/UpdateJob",
		"/v1.JobService/DeleteJob",
		"/v1.JobService/RunJob",
		"/v1.DatabaseService/CreateManagedDatabase",
		"/v1.DatabaseService/DeleteManagedDatabase",
		"/v1.DatabaseService/BackupManagedDatabase",
		"/v1.DatabaseService/RestoreManagedDatabase",
		"/v1.DatabaseService/SetManagedDatabaseMemory",
		"/v1.DatabaseService/AddManagedDatabaseReplica",
		"/v1.DatabaseService/RemoveManagedDatabaseReplica",
		"/v1.DatabaseService/PromoteManagedDatabaseReplica",
		"/v1.SandboxService/CreateSandbox",
		"/v1.SandboxService/DestroySandbox",
		"/v1.SandboxService/ExecSandbox",
		"/v1.SandboxService/RunSandbox",
		"/v1.SandboxService/StartSandbox",
		"/v1.SandboxService/PauseSandbox",
		"/v1.SandboxService/ForkSandbox",
		"/v1.SandboxService/SnapshotSandbox",
		"/v1.SandboxService/CreateSandboxVolume",
		"/v1.SandboxService/BuildSandboxTemplate",
		"/v1.SandboxService/SetSandboxPool",
		"/v1.PreviewService/UpsertPreview",
		"/v1.WasmService/CreateWasmFunction",
		"/v1.WasmService/DeleteWasmFunction",
		"/v1.TeamService/CreateTeam",
		"/v1.TeamService/AddTeamMember",
		"/v1.TeamService/SetTeamQuota",
		"/v1.TeamService/UpsertSSOProvider":
		return true
	default:
		return false
	}
}

func isPublicProtectedProcedure(procedure string) bool {
	switch procedure {
	case "/v1.AuthService/Login",
		"/v1.AuthService/CreateInitialAdmin",
		"/v1.AgentService/EnrollNode":
		return true
	default:
		return false
	}
}

func ClientIPHeader(request *http.Request) string { return request.RemoteAddr }
