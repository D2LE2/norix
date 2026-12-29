package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BackupDestinationHandler reads, changes and checks the place outside of the nodes for the backups (#484).
// Everybody sees if there is one; only owners and admins see its key and can change it.
func BackupDestinationHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		// A stolen access token must not send the next backups to another place.
		find := sessionFromRequest
		if request.Method == http.MethodGet {
			find = identityFromRequest
		}
		identity, err := find(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		ctx, tenant := request.Context(), identity.OrganizationID
		if request.Method == http.MethodGet {
			destination, err := db.GetBackupDestination(ctx, appPool, tenant)
			if requireMutator(identity) != nil {
				destination.AccessKeyID = ""
			}
			answerDestination(response, destination, err)
			return
		}
		if requireMutator(identity) != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		if request.Method == http.MethodPost {
			answerDestination(response, map[string]bool{"ok": true}, db.CheckBackupDestination(ctx, appPool, tenant))
			return
		}
		var body struct {
			db.BackupDestination
			SecretKey string `json:"secret_key"`
		}
		if err := json.NewDecoder(io.LimitReader(request.Body, 16<<10)).Decode(&body); err != nil {
			http.Error(response, "the request is not valid", http.StatusBadRequest)
			return
		}
		in := body.BackupDestination
		in.SecretKey = body.SecretKey
		saved, err := db.SaveBackupDestination(ctx, appPool, tenant, in, actorOf(identity))
		answerDestination(response, saved, err)
	}
}

func actorOf(identity auth.SessionIdentity) db.AuditActor {
	return db.AuditActor{UserID: identity.UserID, Email: identity.Email}
}

func answerDestination(response http.ResponseWriter, body any, err error) {
	switch {
	case errors.Is(err, db.ErrBackupDestination):
		http.Error(response, err.Error(), http.StatusBadRequest)
	case err != nil:
		http.Error(response, internalError("backup destination", err).Error(), http.StatusInternalServerError)
	default:
		writeJSON(response, body)
	}
}
