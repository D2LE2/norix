package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

type githubPushPayload struct {
	Ref        string `json:"ref"`
	Deleted    bool   `json:"deleted"`
	Repository struct {
		CloneURL string `json:"clone_url"`
		HTMLURL  string `json:"html_url"`
		SSHURL   string `json:"ssh_url"`
	} `json:"repository"`
}

// GitHubWebhook handles POST /hooks/github/{token}
func GitHubWebhook(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		token := strings.TrimSpace(request.PathValue("token"))
		if token == "" {
			http.Error(response, "token required", http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256([]byte(token))
		tokenHash := hex.EncodeToString(sum[:])
		hook, err := db.FindWebhookToken(request.Context(), systemPool, tokenHash)
		if errors.Is(err, db.ErrWebhookNotFound) {
			http.Error(response, "unknown webhook token", http.StatusUnauthorized)
			return
		}
		if err != nil {
			slog.Error("find webhook", "error", err)
			http.Error(response, "could not read the webhook", http.StatusInternalServerError)
			return
		}
		orgID, workloadID := hook.OrganizationID, hook.WorkloadID
		if hook.Legacy {
			slog.Warn("push refused: this webhook is from before 1.0.0-rc.1", "workload_id", workloadID, "webhook_id", hook.ID)
			http.Error(response, "this webhook is from an old version of Norix and does not work since 1.0.0: "+
				"create a new one in the settings of the app, and write its address and its secret here", http.StatusGone)
			return
		}
		body, err := io.ReadAll(io.LimitReader(request.Body, 1<<20))
		if err != nil {
			http.Error(response, "read body", http.StatusBadRequest)
			return
		}
		if !verifyGitHubSignature(hook.Secret, request.Header.Get("X-Hub-Signature-256"), body) {
			http.Error(response, "invalid signature", http.StatusUnauthorized)
			return
		}
		if err := db.TouchWebhookToken(request.Context(), appPool, hook); err != nil {
			slog.Warn("update webhook", "webhook_id", hook.ID, "error", err)
		}
		var payload githubPushPayload
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(response, "invalid json", http.StatusBadRequest)
			return
		}
		ref, buildable, reason := githubPushBuildRef(request.Header.Get("X-GitHub-Event"), payload)
		ignore := func(reason string) {
			// 202 so GitHub does not retry; nothing to build (ping, tag, branch delete, …).
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(response).Encode(map[string]string{"status": "ignored", "reason": reason})
		}
		if !buildable {
			ignore(reason)
			return
		}
		workload, err := db.GetWorkload(request.Context(), appPool, orgID, workloadID)
		if err != nil {
			http.Error(response, "workload not found", http.StatusNotFound)
			return
		}
		// Only the branch of the application: work in progress must not reach production.
		if branch := strings.TrimPrefix(workload.GitRef, "refs/heads/"); branch != "" {
			if ref == "" {
				ref = branch
			}
			if ref != branch {
				ignore("branch " + ref + " is not the one of the application")
				return
			}
		}
		// The workload's configured repository wins: a signed payload must not be able
		// to retarget the build to another repo. The payload URL is only a fallback
		// for workloads that have no git_url yet.
		gitURL := workload.GitURL
		if gitURL == "" {
			gitURL = payload.Repository.CloneURL
		}
		build, err := db.CreateBuild(
			request.Context(),
			appPool,
			orgID,
			workloadID,
			gitURL,
			ref,
			workload.DockerfilePath,
			workload.ContainerPort,
			nil,
			db.AuditActor{Email: "github-webhook"},
		)
		if err != nil {
			if strings.Contains(err.Error(), "workload not found") {
				http.Error(response, "workload not found", http.StatusNotFound)
				return
			}
			http.Error(response, err.Error(), http.StatusBadRequest)
			return
		}
		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(map[string]string{
			"build_id":    build.ID,
			"workload_id": build.WorkloadID,
			"status":      build.Status,
		})
	}
}

// WebhookTokensHandler lists, creates and revokes the push webhooks of an application.
//
//	GET, POST /api/webhooks/workloads/{workloadID}
//	DELETE    /api/webhooks/workloads/{workloadID}/{webhookID}
func WebhookTokensHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		bearer, found := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		if !found {
			http.Error(response, "Bearer token required", http.StatusUnauthorized)
			return
		}
		ctx := request.Context()
		identity, err := findActiveSession(ctx, systemPool, auth.HashSessionToken(strings.TrimSpace(bearer)))
		if err != nil {
			http.Error(response, "session invalid", http.StatusUnauthorized)
			return
		}
		if err := requireMutator(identity); err != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		workloadID := strings.TrimSpace(request.PathValue("workloadID"))
		if _, err := db.GetWorkload(ctx, appPool, identity.OrganizationID, workloadID); err != nil {
			http.Error(response, "workload not found", http.StatusNotFound)
			return
		}
		actor := db.AuditActor{UserID: identity.UserID, Email: identity.Email}
		answer := func(body any) {
			response.Header().Set("Content-Type", "application/json")
			response.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(response).Encode(body)
		}
		failed := func(action string, err error) {
			slog.Error(action, "workload_id", workloadID, "error", err)
			http.Error(response, "could not "+action, http.StatusInternalServerError)
		}

		switch request.Method {
		case http.MethodGet:
			items, err := db.ListWebhookTokens(ctx, appPool, identity.OrganizationID, workloadID)
			if err != nil {
				failed("list webhooks", err)
				return
			}
			answer(map[string]any{"webhooks": items})
		case http.MethodPost:
			token, _, err := auth.NewSessionToken()
			if err != nil {
				failed("create webhook", err)
				return
			}
			secret, _, err := auth.NewSessionToken()
			if err != nil {
				failed("create webhook", err)
				return
			}
			sum := sha256.Sum256([]byte(token))
			if err := db.CreateWebhookToken(ctx, appPool, identity.OrganizationID, workloadID, hex.EncodeToString(sum[:]), secret, actor); err != nil {
				failed("create webhook", err)
				return
			}
			answer(map[string]string{
				"token":       token,
				"webhook_url": "/hooks/github/" + token,
				"secret":      secret,
				"hint":        "Copy the secret now: Norix does not show it again. Set it as the Secret of the GitHub webhook",
			})
		case http.MethodDelete:
			err := db.RevokeWebhookToken(ctx, appPool, identity.OrganizationID, workloadID, request.PathValue("webhookID"), actor)
			if errors.Is(err, db.ErrWebhookNotFound) {
				http.Error(response, err.Error(), http.StatusNotFound)
				return
			}
			if err != nil {
				failed("revoke webhook", err)
				return
			}
			answer(map[string]string{})
		}
	}
}

// githubPushBuildRef decides whether a GitHub delivery should trigger a build and
// returns the branch to build. Only branch pushes build; ping events, tag pushes
// and branch deletions are acknowledged and ignored. An empty event header is
// treated as a push for compatibility with manual/curl deliveries.
func githubPushBuildRef(event string, payload githubPushPayload) (ref string, buildable bool, reason string) {
	event = strings.TrimSpace(event)
	if event != "" && event != "push" {
		return "", false, "event " + event + " ignored"
	}
	if payload.Deleted {
		return "", false, "branch deletion ignored"
	}
	if payload.Ref == "" {
		return "", true, ""
	}
	if !strings.HasPrefix(payload.Ref, "refs/heads/") {
		return "", false, "non-branch ref ignored"
	}
	ref = strings.TrimPrefix(payload.Ref, "refs/heads/")
	if ref == "" {
		return "", false, "empty branch ignored"
	}
	return ref, true, ""
}
