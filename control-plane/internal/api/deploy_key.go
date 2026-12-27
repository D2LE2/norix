package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DeployKeyHandler answers with the public part of the key: GET shows it, POST makes a new one and
// DELETE removes it (#328).
func DeployKeyHandler(appPool, systemPool *pgxpool.Pool, owner db.DeployKeyOwner) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			http.Error(response, err.Error(), http.StatusUnauthorized)
			return
		}
		if request.Method != http.MethodGet && requireMutator(identity) != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		ctx, org, id := request.Context(), identity.OrganizationID, request.PathValue("id")
		actor := db.AuditActor{UserID: identity.UserID, Email: identity.Email}
		var answer any
		switch request.Method {
		case http.MethodPost:
			answer, err = db.CreateDeployKey(ctx, appPool, org, owner, id, actor)
		case http.MethodDelete:
			answer, err = map[string]any{}, db.DeleteDeployKey(ctx, appPool, org, owner, id, actor)
		default:
			answer, err = db.GetDeployKey(ctx, appPool, org, owner, id)
		}
		if errors.Is(err, db.ErrDeployKeyNotFound) {
			http.Error(response, "not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("deploy key", "method", request.Method, "id", id, "error", err)
			http.Error(response, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(response, answer)
	}
}
