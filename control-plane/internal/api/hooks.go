package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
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
		orgID, workloadID, err := db.FindWebhookToken(request.Context(), systemPool, tokenHash)
		if err != nil {
			http.Error(response, "unknown webhook token", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(io.LimitReader(request.Body, 1<<20))
		if err != nil {
			http.Error(response, "read body", http.StatusBadRequest)
			return
		}
		// Per-webhook secret = path token (configure the same value as GitHub "Secret").
		if !verifyGitHubSignature(token, request.Header.Get("X-Hub-Signature-256"), body) {
			http.Error(response, "invalid signature", http.StatusUnauthorized)
			return
		}
		var payload githubPushPayload
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(response, "invalid json", http.StatusBadRequest)
			return
		}
		ref, buildable, reason := githubPushBuildRef(request.Header.Get("X-GitHub-Event"), payload)
		if !buildable {
			// 202 so GitHub does not retry; nothing to build (ping, tag, branch delete, …).
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(response).Encode(map[string]string{"status": "ignored", "reason": reason})
			return
		}
		workload, err := db.GetWorkload(request.Context(), appPool, orgID, workloadID)
		if err != nil {
			http.Error(response, "workload not found", http.StatusNotFound)
			return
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

// CreateWebhookTokenHandler returns a token for GitHub push hooks.
func CreateWebhookTokenHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		authHeader := request.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			http.Error(response, "Bearer token required", http.StatusUnauthorized)
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		identity, err := findActiveSession(request.Context(), systemPool, auth.HashSessionToken(token))
		if err != nil {
			http.Error(response, "session invalid", http.StatusUnauthorized)
			return
		}
		if err := requireMutator(identity); err != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		workloadID := strings.TrimSpace(request.PathValue("workloadID"))
		if workloadID == "" {
			http.Error(response, "workload id required", http.StatusBadRequest)
			return
		}
		if _, err := db.GetWorkload(request.Context(), appPool, identity.OrganizationID, workloadID); err != nil {
			http.Error(response, "workload not found", http.StatusNotFound)
			return
		}
		plain, _, err := auth.NewSessionToken()
		if err != nil {
			http.Error(response, "token mint failed", http.StatusInternalServerError)
			return
		}
		sum := sha256.Sum256([]byte(plain))
		if err := db.EnsureWebhookToken(request.Context(), appPool, identity.OrganizationID, workloadID, hex.EncodeToString(sum[:])); err != nil {
			http.Error(response, "could not store webhook token", http.StatusInternalServerError)
			return
		}
		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(map[string]string{
			"token":       plain,
			"webhook_url": "/hooks/github/" + plain,
			"secret":      plain,
			"hint":        "Set GitHub webhook Secret to this token; Norix verifies X-Hub-Signature-256",
		})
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
		return "main", true, ""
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
