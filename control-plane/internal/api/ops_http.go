package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func OpsBackupsHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := sessionFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		switch request.Method {
		case http.MethodGet:
			items, listErr := db.ListBackups(request.Context(), appPool, identity.OrganizationID)
			if listErr != nil {
				http.Error(response, internalError("read for a page", listErr).Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(response, map[string]any{"backups": items})
		case http.MethodPost:
			// A backup holds the whole database, not only what a member may read.
			if err := requireMutator(identity); err != nil {
				http.Error(response, "owner or admin role required", http.StatusForbidden)
				return
			}
			backup, createErr := db.CreatePostgresBackup(request.Context(), appPool, identity.OrganizationID, identity.Email)
			if createErr != nil && backup.ID == "" {
				http.Error(response, createErr.Error(), http.StatusBadRequest)
				return
			}
			status := http.StatusCreated
			if createErr != nil {
				status = http.StatusBadRequest
			}
			response.WriteHeader(status)
			writeJSON(response, map[string]any{"backup": backup, "error": errorString(createErr)})
		default:
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func OpsRestoreHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		identity, err := sessionFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		if err := requireMutator(identity); err != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		backupID := strings.TrimSpace(request.PathValue("backupID"))
		backup, restoreErr := db.RestorePostgresBackup(request.Context(), appPool, identity.OrganizationID, backupID)
		systemPool.Reset()
		if restoreErr != nil && backup.ID == "" {
			http.Error(response, restoreErr.Error(), http.StatusBadRequest)
			return
		}
		status := http.StatusOK
		if restoreErr != nil {
			status = http.StatusBadRequest
		}
		response.WriteHeader(status)
		writeJSON(response, map[string]any{"backup": backup, "error": errorString(restoreErr)})
	}
}

func OpsBackupDownloadHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		identity, err := sessionFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		if err := requireMutator(identity); err != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		backupID := strings.TrimSpace(request.PathValue("backupID"))
		backup, err := db.GetBackup(request.Context(), appPool, identity.OrganizationID, backupID)
		if err != nil {
			http.Error(response, err.Error(), http.StatusNotFound)
			return
		}
		if backup.Status == "failed" || backup.Filename == "" {
			http.Error(response, "backup file is not available", http.StatusBadRequest)
			return
		}
		path, err := db.BackupFile(request.Context(), appPool, identity.OrganizationID, backup)
		if err != nil {
			http.Error(response, "backup file missing on disk", http.StatusNotFound)
			return
		}
		response.Header().Set("Content-Type", "application/sql")
		response.Header().Set("Content-Disposition", `attachment; filename="`+backup.Filename+`"`)
		http.ServeFile(response, request, path)
	}
}

func OpsAlertsHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		identity, err := sessionFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		items, listErr := db.ListAlerts(request.Context(), appPool, identity.OrganizationID, 50)
		if listErr != nil {
			http.Error(response, internalError("read for a page", listErr).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]any{"alerts": items})
	}
}

// TasksHandler lists what is running now, for the indicator that every page of the panel shows.
func TasksHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		tasks, err := db.ListTasks(request.Context(), appPool, identity.OrganizationID)
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]any{"tasks": tasks})
	}
}

// HomeHandler gives everything that the first page of the panel shows, except the nodes.
func HomeHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		home, err := db.GetHome(request.Context(), appPool, identity.OrganizationID)
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, home)
	}
}

// AppDeploymentsHandler lists the last deployments of an application.
func AppDeploymentsHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		items, err := db.ListAppDeployments(request.Context(), appPool, identity.OrganizationID, request.PathValue("workloadID"))
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]any{"deployments": items})
	}
}

// NodeResourcesHandler lists what a node runs.
func NodeResourcesHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		items, err := db.ListNodeResources(request.Context(), appPool, identity.OrganizationID, request.PathValue("nodeID"))
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]any{"resources": items})
	}
}

// ProjectConnectionsHandler says which app uses which database, for the map of a project.
func ProjectConnectionsHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		found, err := db.ListProjectConnections(request.Context(), appPool, identity.OrganizationID, request.PathValue("projectID"))
		if errors.Is(err, db.ErrProjectNotFound) {
			http.Error(response, db.ErrProjectNotFound.Error(), http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]any{"connections": found})
	}
}

// ProjectPageHandler gives a project with its environments and everything that it has.
func ProjectPageHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		page, err := db.GetProjectPage(request.Context(), appPool, identity.OrganizationID, request.PathValue("projectID"))
		if errors.Is(err, db.ErrProjectNotFound) {
			http.Error(response, db.ErrProjectNotFound.Error(), http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		for i := range page.Resources {
			resource := &page.Resources[i]
			resource.Address = appEndpoint(resource.NodeAddress, resource.HostPort, ownPrefixes())
		}
		writeJSON(response, page)
	}
}

func sessionFromRequest(request *http.Request, systemPool *pgxpool.Pool) (auth.SessionIdentity, error) {
	header := request.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return auth.SessionIdentity{}, errUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	return findActiveSession(request.Context(), systemPool, auth.HashSessionToken(token))
}

// identityFromRequest also accepts a personal access token, for clients that are not a browser.
func identityFromRequest(request *http.Request, systemPool *pgxpool.Pool) (auth.SessionIdentity, error) {
	identity, err := sessionFromRequest(request, systemPool)
	if err == nil || errors.Is(err, errUnauthorized) {
		return identity, err
	}
	token := strings.TrimSpace(strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer "))
	identity, err = db.FindIdentityByPATHash(request.Context(), systemPool, auth.HashSessionToken(token))
	if err == nil && identity.ReadOnly && request.Method != http.MethodGet {
		return auth.SessionIdentity{}, errReadOnlyToken
	}
	return identity, err
}

// refuse answers to a request without a valid session. A database that does not answer is another thing, and its
// text is only for the log.
func refuse(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errUnauthorized), errors.Is(err, errReadOnlyToken):
		http.Error(response, err.Error(), http.StatusUnauthorized)
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(response, "session is invalid or expired", http.StatusUnauthorized)
	default:
		slog.Error("look up session", "error", err)
		http.Error(response, "could not check the session, try again", http.StatusServiceUnavailable)
	}
}

var errUnauthorized = &httpError{message: "Bearer token required"}

type httpError struct{ message string }

func (err *httpError) Error() string { return err.message }

func writeJSON(response http.ResponseWriter, payload any) {
	response.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(response).Encode(payload)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// AssistantExamplesHandler gives the apps that the page of the assistants can name in its questions.
func AssistantExamplesHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		apps, err := db.ListAssistantExamples(request.Context(), appPool, identity.OrganizationID)
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]any{"apps": apps})
	}
}
