package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/D2LE2/norix/control-plane/internal/api"
	"github.com/D2LE2/norix/control-plane/internal/auditstream"
	"github.com/D2LE2/norix/control-plane/internal/autoscaler"
	norixdb "github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
	"github.com/D2LE2/norix/control-plane/internal/ha"
	"github.com/D2LE2/norix/control-plane/internal/localruntime"
	"github.com/D2LE2/norix/control-plane/internal/ops"
	"github.com/D2LE2/norix/control-plane/internal/secrets"
	"github.com/D2LE2/norix/control-plane/internal/statuspage"
	"github.com/D2LE2/norix/control-plane/internal/telemetry"
	"github.com/D2LE2/norix/control-plane/internal/version"
	"github.com/D2LE2/norix/control-plane/internal/webui"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/joho/godotenv/autoload"
)

var logger = slog.New(slog.NewTextHandler(os.Stdout, nil))

func newHandler(authService api.AuthService) http.Handler {
	appPool, systemPool := authService.AppPool(), authService.SystemPool()
	mux := http.NewServeMux()
	apiMux := http.NewServeMux()
	var interceptors []connect.ServerInterceptor
	interceptors = append(interceptors, api.NewRateLimiter(30).Interceptor())
	if systemPool != nil {
		interceptors = append(interceptors, api.WithAuthentication(systemPool))
	}
	server := connect.NewServer(interceptors...)
	paasv1connect.RegisterAuthServiceHandler(server, authService)
	if systemPool != nil {
		paasv1connect.RegisterProjectServiceHandler(server, api.NewProjectService(appPool))
		paasv1connect.RegisterWorkloadServiceHandler(server, api.NewWorkloadService(appPool))
		paasv1connect.RegisterAgentServiceHandler(server, api.NewAgentService(appPool, systemPool))
		paasv1connect.RegisterMetricsServiceHandler(server, api.NewMetricsService(appPool))
		paasv1connect.RegisterAuditServiceHandler(server, api.NewAuditService(appPool))
		paasv1connect.RegisterDatabaseServiceHandler(server, api.NewDatabaseService(appPool))
		paasv1connect.RegisterSandboxServiceHandler(server, api.NewSandboxService(appPool))
		paasv1connect.RegisterPreviewServiceHandler(server, api.NewPreviewService(appPool))
		paasv1connect.RegisterWasmServiceHandler(server, api.NewWasmService(appPool))
		paasv1connect.RegisterTeamServiceHandler(server, api.NewTeamService(appPool))
		paasv1connect.RegisterJobServiceHandler(server, api.NewJobService(appPool))
	}
	connecthttp.Mount(apiMux, server)
	mux.Handle("/api/", http.StripPrefix("/api", apiMux))

	mux.HandleFunc("GET /healthz", func(response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Content-Type", "text/plain; charset=utf-8")
		response.WriteHeader(http.StatusOK)
		_, _ = response.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /status", statuspage.Handler(appPool, version.Current()))
	mux.HandleFunc("GET /api/status", statuspage.Handler(appPool, version.Current()))
	if systemPool != nil {
		mux.HandleFunc("POST /hooks/sandbox/{triggerID}", api.SandboxTriggerHook(appPool, systemPool))
		mux.HandleFunc("POST /hooks/github/{token}", api.GitHubWebhook(appPool, systemPool))
		webhookTokens := api.WebhookTokensHandler(appPool, systemPool)
		mux.HandleFunc("GET /api/webhooks/workloads/{workloadID}", webhookTokens)
		mux.HandleFunc("POST /api/webhooks/workloads/{workloadID}", webhookTokens)
		mux.HandleFunc("DELETE /api/webhooks/workloads/{workloadID}/{webhookID}", webhookTokens)
		mux.HandleFunc("GET /api/home", api.HomeHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/projects/{projectID}", api.ProjectPageHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/projects/{projectID}/connections", api.ProjectConnectionsHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/apps/{workloadID}/deployments", api.AppDeploymentsHandler(appPool, systemPool))
		mux.HandleFunc("/api/apps/{id}/deploy-key", api.DeployKeyHandler(appPool, systemPool, norixdb.AppDeployKey))
		mux.HandleFunc("/api/compose/{id}/deploy-key", api.DeployKeyHandler(appPool, systemPool, norixdb.ComposeDeployKey))
		api.GitConnections{AppPool: appPool, SystemPool: systemPool}.Register(mux)
		mux.HandleFunc("GET /api/nodes/{nodeID}/resources", api.NodeResourcesHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/domain-proof", api.DomainProofHandler(appPool, systemPool))
		mux.HandleFunc("PUT /api/domain-proof", api.DomainProofHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/domains", api.DomainsHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/domains/{domainID}", api.DomainsHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/people", api.PeopleHandler(appPool, systemPool))
		mux.HandleFunc("POST /api/people/invitations", api.InviteHandler(appPool, systemPool))
		mux.HandleFunc("DELETE /api/people/invitations/{invitationID}", api.CancelInvitationHandler(appPool, systemPool))
		mux.HandleFunc("PUT /api/people/{userID}", api.ChangeRoleHandler(appPool, systemPool))
		mux.HandleFunc("DELETE /api/people/{userID}", api.RemovePersonHandler(appPool, systemPool))
		mux.HandleFunc("POST /api/invitations/open", api.OpenInvitationHandler(systemPool))
		mux.HandleFunc("POST /api/invitations/accept", api.AcceptInvitationHandler(systemPool))
		mux.HandleFunc("GET /api/tasks", api.TasksHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/apps/{id}/usage", api.UsageHandler(appPool, systemPool, norixdb.GetAppUsage))
		mux.HandleFunc("GET /api/compose/{id}/usage", api.UsageHandler(appPool, systemPool, norixdb.GetComposeUsage))
		mux.HandleFunc("GET /api/databases/{id}/usage", api.UsageHandler(appPool, systemPool, norixdb.GetDatabaseUsage))
		mux.HandleFunc("GET /api/assistants/examples", api.AssistantExamplesHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/metrics", api.MetricsPageHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/ops/backups", api.OpsBackupsHandler(appPool, systemPool))
		mux.HandleFunc("POST /api/ops/backups", api.OpsBackupsHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/ops/backups/{backupID}/download", api.OpsBackupDownloadHandler(appPool, systemPool))
		mux.HandleFunc("POST /api/ops/backups/{backupID}/restore", api.OpsRestoreHandler(appPool, systemPool))
		destination := api.BackupDestinationHandler(appPool, systemPool)
		mux.HandleFunc("GET /api/ops/destination", destination)
		mux.HandleFunc("PUT /api/ops/destination", destination)
		mux.HandleFunc("POST /api/ops/destination/check", destination)
		mux.HandleFunc("GET /api/ops/alerts", api.OpsAlertsHandler(appPool, systemPool))
		mux.HandleFunc("POST /api/ops/logs/ingest", api.OpsLogsIngestHandler(appPool, systemPool))
		mux.HandleFunc("POST /api/webhooks/github", api.GitHubPreviewWebhook(appPool))
		mux.HandleFunc("GET /metrics", api.PrometheusMetricsHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/ops/audit/export", api.OpsAuditExportHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/ops/usage/export", api.OpsUsageExportHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/shell/ws", api.ShellBrowserWSHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/agent/shell-ws", api.ShellAgentWSHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/agent/sandbox-ws", api.SandboxAgentHandler(appPool, systemPool))
		mux.HandleFunc("GET "+api.SandboxRelayPath, api.SandboxRelayHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/sandboxes/{sandboxID}/files", api.SandboxFileHandler(appPool, systemPool))
		mux.HandleFunc("PUT /api/sandboxes/{sandboxID}/files", api.SandboxFileHandler(appPool, systemPool))
		mux.HandleFunc("/kit/{sandboxID}/{path...}", api.SandboxKitHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/sandbox-runs/{runID}/artifacts", api.SandboxRunFilesHandler(appPool, systemPool))
		mux.HandleFunc("GET /api/sandboxes/{sandboxID}/terminal", api.SandboxTerminalHandler(appPool, systemPool))
		if os.Getenv("NORIX_E2B") == "1" {
			mux.Handle("/e2b/{project}/{rest...}", api.NewE2BHandler(appPool, systemPool))
		}
		mux.Handle("/mcp", api.NewAssistantHandler(appPool, systemPool, apiMux))
		mux.HandleFunc("GET /oidc/{organizationID}/.well-known/openid-configuration", api.IdentityDiscoveryHandler(systemPool))
		mux.HandleFunc("GET /oidc/{organizationID}/jwks", api.IdentityKeysHandler(systemPool))
		mux.HandleFunc("GET /auth/oidc/providers", api.OIDCProvidersHandler(systemPool))
		mux.HandleFunc("GET /auth/oidc/start", api.OIDCStartHandler(systemPool))
		mux.HandleFunc("GET /auth/oidc/callback", api.OIDCCallbackHandler(systemPool))
		mux.HandleFunc("GET /auth/saml/providers", api.SAMLProvidersHandler(systemPool))
		mux.HandleFunc("GET /auth/saml/start", api.SAMLStartHandler(systemPool))
		mux.HandleFunc("GET /auth/saml/metadata", api.SAMLMetadataHandler(systemPool))
		mux.HandleFunc("POST /auth/saml/acs", api.SAMLACSHandler(systemPool))
	}
	mux.Handle("/", webui.Handler())

	return mux
}

func httpAddress() string {
	if address := os.Getenv("HTTP_ADDR"); address != "" {
		return address
	}
	return ":8080"
}

func main() {
	// Subcommands mirror norix-agent: check | update | uninstall
	if code := runCLI(os.Args[1:]); code >= 0 {
		os.Exit(code)
	}

	migrateOnly := flag.Bool("migrate-only", false, "apply migrations and exit")
	flag.Parse()

	ctx := context.Background()
	authService := api.AuthService{}
	databaseURL := os.Getenv("DATABASE_URL")
	migrationURL := os.Getenv("MIGRATION_DATABASE_URL")
	if migrationURL == "" {
		migrationURL = databaseURL
	}
	migrate := func(url string) {
		if url == "" {
			logger.Error("DATABASE_URL or MIGRATION_DATABASE_URL required for migrations")
			os.Exit(1)
		}
		if err := norixdb.Migrate(url); err != nil {
			// AQUÍ INYECTAMOS EL ERROR ACCIONABLE (Requisito del issue #294)
			logger.Error("database migrations failed", "error", err)
			logger.Error("HINT: The migration user must be the database OWNER or have GRANT privileges. Verify MIGRATION_DATABASE_URL.")
			os.Exit(1)
		}
		logger.Info("database migrations completed")
	}

	// 2. Uso en -migrate-only
	if *migrateOnly {
		migrate(migrationURL)
		return
	}

	if err := secrets.RequireConfigured(); err != nil {
		logger.Error("secrets key required", "error", err)
		os.Exit(1)
	}
	if secrets.InsecureDevAllowed() {
		if _, err := secrets.KeyFromEnv(); err != nil {
			logger.Warn("NORIX_ALLOW_INSECURE_DEV_SECRETS=1: storing TOTP/WireGuard secrets in plaintext")
		}
	}

	if databaseURL != "" {
		if migrationURL != databaseURL {
			migrate(migrationURL) // Migra con el rol owner
		} else {
			migrate(databaseURL) // Fallback para dev local
		}

		appPool, err := norixdb.Open(ctx, databaseURL)
		if err != nil {
			logger.Error("database connection failed", "error", err)
			os.Exit(1)
		}
		defer appPool.Close()

		if role, bypasses, err := norixdb.RoleBypassesRLS(ctx, appPool); err != nil {
			logger.Error("could not check the database role", "error", err)
			os.Exit(1)
		} else if bypasses {
			logger.Error("DATABASE_URL uses a role that ignores row level security: tenants are not isolated by the database. Use "+norixdb.AppRole+" there and the owner only in MIGRATION_DATABASE_URL", "role", role)
		}
		systemPool, err := norixdb.OpenSystem(ctx, migrationURL)
		if err != nil {
			logger.Error("system database connection failed", "error", err)
			os.Exit(1)
		}
		defer systemPool.Close()
		authService = api.NewAuthService(appPool, systemPool)
		logger.Info("database connected")
		if err := authService.LogBootstrapToken(ctx, logger); err != nil {
			logger.Error("could not check for an administrator", "error", err)
			os.Exit(1)
		}

		if n, err := norixdb.BackfillEncryptWorkloadEnvs(ctx, systemPool); err != nil {
			logger.Error("workload env encryption backfill failed", "error", err)
			os.Exit(1)
		} else if n > 0 {
			logger.Info("encrypted legacy plaintext workload env_vars", "rows", n)
		}

		if n, err := norixdb.BackfillEncryptSSOSecrets(ctx, systemPool); err != nil {
			logger.Error("sso client secret encryption backfill failed", "error", err)
			os.Exit(1)
		} else if n > 0 {
			logger.Info("encrypted legacy plaintext sso client secrets", "rows", n)
		}

		if n, err := norixdb.SeedBootstrapJoinToken(ctx, systemPool); err != nil {
			logger.Warn("bootstrap join token seed failed", "error", err)
		} else if n > 0 {
			logger.Info("seeded bootstrap join token for agent enroll", "tokens", n)
		}

		backgroundCtx, cancelBackground := context.WithCancel(context.Background())
		defer cancelBackground()

		telemetry.Start(backgroundCtx, logger, version.Current())
		logger.Info("norix version", "version", version.Current())

		api.StartSandboxPeers(backgroundCtx, systemPool)
		// HTTP always serves; background reconcile/cleanup/autoscaler are leader-only (S17).
		holderID := haHolderID()
		go ha.RunElection(backgroundCtx, systemPool, ha.ElectionConfig{
			Name:       "control-plane",
			HolderID:   holderID,
			TTL:        ha.DefaultLeaseTTL(),
			RenewEvery: 5 * time.Second,
			RetryEvery: 5 * time.Second,
		}, logger, func(leaderCtx context.Context) {
			go localruntime.Start(leaderCtx, systemPool, logger)
			go ops.Start(leaderCtx, systemPool, logger)
			go runLeaderCleanup(leaderCtx, systemPool, logger)
			go runJobs(leaderCtx, systemPool, logger)
			go api.RunSandboxBatches(leaderCtx, authService.AppPool(), systemPool)
			go auditstream.Run(leaderCtx, systemPool, logger)
			if autoscaler.Enabled() {
				logger.Info("autoscaler enabled", "env", "NORIX_AUTOSCALER")
				go autoscaler.Start(leaderCtx, systemPool, logger)
			}
		})
	}

	handler := api.WithSandboxPorts(authService.AppPool(), authService.SystemPool(),
		api.WithRequestMetrics(api.WithClientCertFingerprint(api.WithCORS(newHandler(authService)))))
	server := &http.Server{
		Addr:              httpAddress(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	tlsCert := strings.TrimSpace(os.Getenv("NORIX_TLS_CERT"))
	tlsKey := strings.TrimSpace(os.Getenv("NORIX_TLS_KEY"))
	if tlsCert != "" && tlsKey != "" {
		tlsCfg, err := api.LoadOptionalAgentMTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12})
		if err != nil {
			logger.Error("agent mTLS CA config failed", "error", err)
			os.Exit(1)
		}
		server.TLSConfig = tlsCfg
	} else if strings.TrimSpace(os.Getenv("NORIX_AGENT_MTLS_CA")) != "" {
		logger.Warn("NORIX_AGENT_MTLS_CA set but NORIX_TLS_CERT/KEY missing; client certs require HTTPS")
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-shutdown
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
	}()

	logger.Info("control plane started", "address", server.Addr, "tls", tlsCert != "" && tlsKey != "")
	var serveErr error
	if tlsCert != "" && tlsKey != "" {
		serveErr = server.ListenAndServeTLS(tlsCert, tlsKey)
	} else {
		serveErr = server.ListenAndServe()
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		logger.Error("control plane stopped", "error", serveErr)
		os.Exit(1)
	}
}

func haHolderID() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "unknown"
	}
	return fmt.Sprintf("%s-%d", hostname, os.Getpid())
}

// runJobs starts the scheduled jobs (#482) and moves the restores of volumes (#484). An old leader that has not noticed it yet does no harm: the
// database gives each time once.
func runJobs(ctx context.Context, systemPool *pgxpool.Pool, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		nodes, err := norixdb.RunDueJobs(ctx, systemPool)
		if err != nil && ctx.Err() == nil {
			logger.Error("scheduled jobs", "error", err)
		}
		for _, node := range nodes {
			api.NotifyDesiredChanged(node)
		}
		moved, err := norixdb.AdvanceVolumeRestores(ctx, systemPool)
		if err != nil && ctx.Err() == nil {
			logger.Error("restore volumes", "error", err)
		}
		if moved {
			api.NotifyDesiredChanged("")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runLeaderCleanup owns session expiry, stale nodes, orphan reschedule, and purge.
// It covers all tenants, so it needs the system pool.
func runLeaderCleanup(ctx context.Context, systemPool *pgxpool.Pool, logger *slog.Logger) {
	sessionTicker := time.NewTicker(time.Hour)
	// 15s tick + 30s stale ⇒ orphan reschedule typically < 60s (S7 DoD).
	nodeTicker := time.NewTicker(15 * time.Second)
	defer sessionTicker.Stop()
	defer nodeTicker.Stop()

	cleanupSessions := func() {
		removed, err := norixdb.CleanupExpiredSessions(context.Background(), systemPool)
		if err != nil {
			logger.Error("session cleanup failed", "error", err)
			return
		}
		if oidcRemoved, oidcErr := norixdb.CleanupExpiredOIDCLoginStates(context.Background(), systemPool); oidcErr != nil {
			logger.Error("oidc state cleanup failed", "error", oidcErr)
		} else if oidcRemoved > 0 {
			logger.Info("oidc state cleanup completed", "removed", oidcRemoved)
		}
		logger.Info("session cleanup completed", "removed", removed)
	}
	listeningSince := time.Now()
	cleanupNodes := func() {
		if norixdb.NodesHadTimeToReport(time.Since(listeningSince)) {
			marked, err := ops.MarkStaleNodes(context.Background(), systemPool, logger)
			if err != nil {
				logger.Error("stale node cleanup failed", "error", err)
				return
			}
			if marked > 0 {
				logger.Info("marked stale nodes offline", "count", marked)
			}
		}
		moved, rescheduleErr := norixdb.RescheduleAllOrphans(context.Background(), systemPool)
		if rescheduleErr != nil {
			logger.Error("replica reschedule failed", "error", rescheduleErr)
			return
		}
		if moved > 0 {
			logger.Info("rescheduled orphan replicas", "count", moved)
		}
		purged, purgeErr := norixdb.PurgeAllDeletingWorkloads(context.Background(), systemPool)
		if purgeErr != nil {
			logger.Error("purge deleting workloads failed", "error", purgeErr)
			return
		}
		if purged > 0 {
			logger.Info("purged deleted workloads", "count", purged)
		}
	}

	cleanupSessions()
	cleanupNodes()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sessionTicker.C:
			cleanupSessions()
		case <-nodeTicker.C:
			cleanupNodes()
		}
	}
}
