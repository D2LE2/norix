package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/D2LE2/norix/control-plane/internal/notify"
	"github.com/jackc/pgx/v5/pgxpool"
)

type githubPREvent struct {
	Action string `json:"action"`
	Number int32  `json:"number"`
	Repo   struct {
		FullName string `json:"full_name"`
		CloneURL string `json:"clone_url"`
		SSHURL   string `json:"ssh_url"`
	} `json:"repository"`
	PullRequest struct {
		Number int32 `json:"number"`
		Head   struct {
			Ref  string `json:"ref"`
			SHA  string `json:"sha"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
		HTMLURL string `json:"html_url"`
	} `json:"pull_request"`
}

// GitHub shows a 5xx as a failed delivery, which can be sent again. The reason is only for the log (#377).
const previewFailed = "the preview could not be changed; the log of the control plane has the reason"

// GitHubPreviewWebhook handles POST /api/webhooks/github (#21).
// On pull_request opened/synchronize/reopened it upserts a git workload, queues a
// build, sets a unique preview URL, and comments on the PR when NORIX_GITHUB_TOKEN
// is set. closed (or TTL GC) destroys the preview and deletes the workload.
func GitHubPreviewWebhook(pool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(request.Body, 1<<20))
		if err != nil {
			http.Error(response, "read body", http.StatusBadRequest)
			return
		}
		secret := strings.TrimSpace(os.Getenv("NORIX_GITHUB_WEBHOOK_SECRET"))
		if secret == "" {
			http.Error(response, "NORIX_GITHUB_WEBHOOK_SECRET is required", http.StatusServiceUnavailable)
			return
		}
		if !verifyGitHubSignature(secret, request.Header.Get("X-Hub-Signature-256"), body) {
			http.Error(response, "invalid signature", http.StatusUnauthorized)
			return
		}
		event := strings.TrimSpace(request.Header.Get("X-GitHub-Event"))
		slog.Info("github webhook", "event", event, "bytes", len(body))

		if event != "" && event != "pull_request" && event != "ping" {
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusAccepted)
			_, _ = response.Write([]byte(`{"ok":true,"ignored":true}`))
			return
		}
		if event == "ping" {
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusAccepted)
			_, _ = response.Write([]byte(`{"ok":true}`))
			return
		}

		var payload githubPREvent
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(response, "invalid json", http.StatusBadRequest)
			return
		}
		if payload.Number == 0 {
			payload.Number = payload.PullRequest.Number
		}

		orgID := strings.TrimSpace(os.Getenv("NORIX_PREVIEW_ORG_ID"))
		projectID := strings.TrimSpace(os.Getenv("NORIX_PREVIEW_PROJECT_ID"))
		if orgID == "" || projectID == "" || payload.Number <= 0 || payload.Repo.FullName == "" {
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusAccepted)
			_, _ = response.Write([]byte(`{"ok":true,"skipped":"preview org/project not configured"}`))
			return
		}

		ctx := request.Context()
		result := map[string]any{"ok": true, "action": payload.Action, "pr": payload.Number}

		switch payload.Action {
		case "closed":
			if err := destroyPreview(ctx, pool, orgID, projectID, payload.Repo.FullName, payload.Number, func(ctx context.Context, id int64, text string) (int64, error) {
				return notify.PostOrUpdatePRComment(ctx, payload.Repo.FullName, payload.Number, id, text)
			}); err != nil {
				slog.Error("preview destroy", "repo", payload.Repo.FullName, "pr", payload.Number, "error", err)
				http.Error(response, previewFailed, http.StatusInternalServerError)
				return
			}
			result["status"] = "destroyed"
		case "opened", "reopened", "synchronize", "ready_for_review":
			// Anyone can open one, and a preview runs its code on the server, next to the other apps (#350).
			if !strings.EqualFold(payload.PullRequest.Head.Repo.FullName, payload.Repo.FullName) {
				result["skipped"] = "the pull request comes from another repository"
				break
			}
			out, err := deployPreview(ctx, pool, orgID, previewRequest{
				projectID: projectID, repo: payload.Repo.FullName, number: payload.Number,
				gitURL: firstNonEmpty(payload.Repo.CloneURL, payload.Repo.SSHURL), ref: firstNonEmpty(payload.PullRequest.Head.SHA, payload.PullRequest.Head.Ref, "main"),
				dockerfile: previewDockerfile(), port: previewContainerPort(),
				comment: func(ctx context.Context, id int64, text string) (int64, error) {
					return notify.PostOrUpdatePRComment(ctx, payload.Repo.FullName, payload.Number, id, text)
				},
			})
			if errors.Is(err, errPreviewOverQuota) {
				http.Error(response, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			if err != nil {
				slog.Error("preview deploy", "repo", payload.Repo.FullName, "pr", payload.Number, "error", err)
				http.Error(response, previewFailed, http.StatusInternalServerError)
				return
			}
			result["status"] = out.Status
			result["preview_url"] = out.PreviewURL
			result["workload_id"] = out.WorkloadID
			result["build_id"] = out.BuildID
		default:
			result["ignored"] = true
		}

		response.Header().Set("Content-Type", "application/json")
		response.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(response).Encode(result)
	}
}

type previewDeployResult struct {
	Status     string
	PreviewURL string
	WorkloadID string
	BuildID    string
}

const (
	previewCPUShares = 1024
	previewMemoryMB  = 512
)

var errPreviewOverQuota = errors.New("the preview does not fit in the limits of the team")

// commentWriter writes in the pull request, or changes the comment with this id. It returns the id.
type commentWriter func(ctx context.Context, id int64, text string) (int64, error)

// previewRequest is a pull request that gets a preview, from the webhook of the settings or from a connected account.
type previewRequest struct {
	projectID, environmentID string
	repo, url                string
	number                   int32
	gitURL, ref, dockerfile  string
	port                     int32
	comment                  commentWriter
	// link gives a new app the access to its repository.
	link func(ctx context.Context, workloadID string) error
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func deployPreview(ctx context.Context, pool *pgxpool.Pool, orgID string, in previewRequest) (previewDeployResult, error) {
	projectID, gitURL, ref, port, dockerfile := in.projectID, in.gitURL, in.ref, in.port, in.dockerfile
	if gitURL == "" {
		return previewDeployResult{}, fmt.Errorf("repository clone url missing")
	}
	if err := gitssrf.ValidateGitURL(gitURL); err != nil {
		return previewDeployResult{}, err
	}
	host := db.PreviewHostname(in.repo, in.number)
	previewURL := db.PreviewPublicURL(host)

	workload, found, err := db.FindPreviewWorkload(ctx, pool, orgID, projectID, in.repo, in.number)
	if err != nil {
		return previewDeployResult{}, err
	}
	if !found {
		if err := db.CheckProjectQuota(ctx, pool, orgID, projectID, db.QuotaDelta{
			AdditionalPreviews: 1, AdditionalWorkloads: 1, AdditionalReplicas: 1,
			AdditionalCPU: db.ApproxVCPU(previewCPUShares), AdditionalMemoryMB: previewMemoryMB,
		}); err != nil {
			if strings.Contains(err.Error(), "exceeded") {
				return previewDeployResult{}, fmt.Errorf("%w: %w", errPreviewOverQuota, err)
			}
			return previewDeployResult{}, err
		}
		workload, err = db.CreateWorkload(ctx, pool, orgID, db.Workload{
			ProjectID:      projectID,
			EnvironmentID:  in.environmentID,
			Name:           db.PreviewWorkloadName(in.repo, in.number),
			Runtime:        "container",
			SourceKind:     "git",
			GitURL:         gitURL,
			GitRef:         ref,
			DockerfilePath: dockerfile,
			ImageOrSource:  "pending-build",
			ContainerPort:  port,
			Domain:         host,
			ReplicaCount:   1,
			CPUShares:      previewCPUShares,
			MemoryLimitMB:  previewMemoryMB,
		}, db.AuditActor{Email: "github-preview-webhook"})
		if err != nil {
			return previewDeployResult{}, err
		}
	} else {
		workload.GitURL = gitURL
		workload.GitRef = ref
		workload.DockerfilePath = dockerfile
		workload.ContainerPort = port
		workload.Domain = host
		workload.SourceKind = "git"
		if _, err := db.UpdateWorkload(ctx, pool, orgID, workload, db.AuditActor{Email: "github-preview-webhook"}); err != nil {
			return previewDeployResult{}, err
		}
	}

	if in.link != nil {
		if err := in.link(ctx, workload.ID); err != nil {
			return previewDeployResult{}, err
		}
	}
	if _, err := db.AssignDomain(ctx, pool, orgID, workload.ID, host, "", db.AuditActor{Email: "github-preview-webhook"}); err != nil {
		return previewDeployResult{}, err
	}

	build, err := db.CreateBuild(
		ctx, pool, orgID, workload.ID, gitURL, ref, dockerfile, port, nil,
		db.AuditActor{Email: "github-preview-webhook"},
	)
	if err != nil {
		return previewDeployResult{}, err
	}

	ttl := previewTTLSeconds()
	stored, err := db.UpsertPRPreview(ctx, pool, orgID, db.PRPreview{
		ProjectID:  projectID,
		Repo:       in.repo,
		PRNumber:   in.number,
		PullURL:    in.url,
		Status:     "building",
		PreviewURL: previewURL,
		TTLSeconds: ttl,
	})
	if err != nil {
		return previewDeployResult{}, err
	}

	commentBody := fmt.Sprintf(
		"## Norix preview\n\nPreview URL: %s\n\nIt opens when the build of `%s` ends.\n\nUpdated: %s",
		previewURL, ref, time.Now().UTC().Format(time.RFC3339),
	)
	if commentID, commentErr := in.comment(ctx, stored.GithubCommentID, commentBody); commentErr != nil {
		slog.Warn("preview comment", "error", commentErr)
	} else if commentID > 0 && commentID != stored.GithubCommentID {
		stored.GithubCommentID = commentID
		_, _ = db.UpsertPRPreview(ctx, pool, orgID, stored)
	}

	return previewDeployResult{
		Status:     "building",
		PreviewURL: previewURL,
		WorkloadID: workload.ID,
		BuildID:    build.ID,
	}, nil
}

func destroyPreview(ctx context.Context, pool *pgxpool.Pool, orgID, projectID, repo string, number int32, comment commentWriter) error {
	stored, err := db.DestroyPRPreview(ctx, pool, orgID, projectID, repo, number,
		db.AuditActor{Email: "github-preview-webhook"})
	if errors.Is(err, db.ErrPreviewNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if stored.GithubCommentID > 0 {
		body := fmt.Sprintf("## Norix preview\n\nPreview destroyed (PR closed or TTL).\n\nUpdated: %s", time.Now().UTC().Format(time.RFC3339))
		_, _ = comment(ctx, stored.GithubCommentID, body)
	}
	return nil
}

func previewContainerPort() int32 {
	raw := strings.TrimSpace(os.Getenv("NORIX_PREVIEW_CONTAINER_PORT"))
	if raw == "" {
		return 80
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 || v > 65535 {
		return 80
	}
	return int32(v)
}

func previewDockerfile() string {
	path := strings.TrimSpace(os.Getenv("NORIX_PREVIEW_DOCKERFILE"))
	if path == "" {
		return "Dockerfile"
	}
	return path
}

func previewTTLSeconds() int32 {
	raw := strings.TrimSpace(os.Getenv("NORIX_PREVIEW_TTL_SECONDS"))
	if raw == "" {
		return 86400
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 86400
	}
	if v < 60 {
		return 60
	}
	if v > 604800 {
		return 604800
	}
	return int32(v)
}

func verifyGitHubSignature(secret, signature string, body []byte) bool {
	signature = strings.TrimSpace(signature)
	if secret == "" || !strings.HasPrefix(signature, "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.TrimPrefix(signature, "sha256=")), []byte(expected))
}
