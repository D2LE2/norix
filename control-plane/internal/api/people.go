package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

const minPassword = 12

func peopleError(response http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, db.ErrAccountExists):
		status = http.StatusConflict
	case errors.Is(err, db.ErrInvitationInvalid), errors.Is(err, db.ErrPersonNotFound):
		status = http.StatusNotFound
	case errors.Is(err, db.ErrPersonProtected):
		status = http.StatusForbidden
	default:
		slog.Error("people", "error", err)
		err = errors.New("internal error")
	}
	http.Error(response, err.Error(), status)
}

func readBody(response http.ResponseWriter, request *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 16<<10)).Decode(into); err != nil {
		http.Error(response, "the request is not valid JSON", http.StatusBadRequest)
		return false
	}
	return true
}

func grantableRole(role string) bool { return role == "admin" || role == "member" }

// PeopleHandler lists who can enter the panel. Only an owner or an admin sees the invitations.
func PeopleHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			http.Error(response, err.Error(), http.StatusUnauthorized)
			return
		}
		people, err := db.ListPeople(request.Context(), appPool, identity.OrganizationID)
		if err != nil {
			peopleError(response, err)
			return
		}
		invitations := []db.Invitation{}
		if requireMutator(identity) == nil {
			if invitations, err = db.ListInvitations(request.Context(), appPool, identity.OrganizationID); err != nil {
				peopleError(response, err)
				return
			}
		}
		writeJSON(response, map[string]any{"me": identity.UserID, "people": people, "invitations": invitations})
	}
}

// manage gives the handler a person who signed in to the panel as an owner or an admin. An access
// token cannot do this: with a stolen one, nobody can create an account that stays.
func manage(systemPool *pgxpool.Pool, handler func(http.ResponseWriter, *http.Request, auth.SessionIdentity, db.AuditActor)) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := sessionFromRequest(request, systemPool)
		if err != nil {
			http.Error(response, err.Error(), http.StatusUnauthorized)
			return
		}
		if requireMutator(identity) != nil {
			http.Error(response, "owner or admin role required", http.StatusForbidden)
			return
		}
		handler(response, request, identity, db.AuditActor{UserID: identity.UserID, Email: identity.Email})
	}
}

func InviteHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return manage(systemPool, func(response http.ResponseWriter, request *http.Request, identity auth.SessionIdentity, actor db.AuditActor) {
		var body struct{ Email, Role string }
		if !readBody(response, request, &body) {
			return
		}
		address, err := mail.ParseAddress(strings.TrimSpace(body.Email))
		if err != nil || address.Name != "" || len(address.Address) > 254 {
			http.Error(response, "the email is not valid", http.StatusBadRequest)
			return
		}
		if !grantableRole(body.Role) {
			http.Error(response, "the role must be admin or member", http.StatusBadRequest)
			return
		}
		token, err := db.CreateInvitation(request.Context(), appPool, systemPool, identity.OrganizationID, address.Address, body.Role, actor)
		if err != nil {
			peopleError(response, err)
			return
		}
		response.Header().Set("Cache-Control", "no-store")
		writeJSON(response, map[string]any{"token": token})
	})
}

func CancelInvitationHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return manage(systemPool, func(response http.ResponseWriter, request *http.Request, identity auth.SessionIdentity, actor db.AuditActor) {
		if err := db.DeleteInvitation(request.Context(), appPool, identity.OrganizationID, request.PathValue("invitationID"), actor); err != nil {
			peopleError(response, err)
			return
		}
		writeJSON(response, map[string]any{})
	})
}

func ChangeRoleHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return manage(systemPool, func(response http.ResponseWriter, request *http.Request, identity auth.SessionIdentity, actor db.AuditActor) {
		var body struct{ Role string }
		if !readBody(response, request, &body) {
			return
		}
		if !grantableRole(body.Role) {
			http.Error(response, "the role must be admin or member", http.StatusBadRequest)
			return
		}
		if err := db.ChangeRole(request.Context(), appPool, identity.OrganizationID, request.PathValue("userID"), body.Role, actor); err != nil {
			peopleError(response, err)
			return
		}
		writeJSON(response, map[string]any{})
	})
}

func RemovePersonHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return manage(systemPool, func(response http.ResponseWriter, request *http.Request, identity auth.SessionIdentity, actor db.AuditActor) {
		if err := db.RemovePerson(request.Context(), appPool, identity.OrganizationID, request.PathValue("userID"), actor); err != nil {
			peopleError(response, err)
			return
		}
		writeJSON(response, map[string]any{})
	})
}

// OpenInvitationHandler and AcceptInvitationHandler have no session: the token is the permission.
// It comes in the body, so that it is not in the log of any proxy.
func OpenInvitationHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		var body struct{ Token string }
		if !readBody(response, request, &body) {
			return
		}
		found, err := db.FindInvitation(request.Context(), systemPool, body.Token)
		if err != nil {
			peopleError(response, err)
			return
		}
		writeJSON(response, found)
	}
}

func AcceptInvitationHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		var body struct{ Token, Name, Password string }
		if !readBody(response, request, &body) {
			return
		}
		name := strings.TrimSpace(body.Name)
		if name == "" || utf8.RuneCountInString(name) > 100 {
			http.Error(response, "write your name, with 100 characters at most", http.StatusBadRequest)
			return
		}
		if len(body.Password) < minPassword {
			http.Error(response, "the password needs at least 12 characters", http.StatusBadRequest)
			return
		}
		// Before the hash, which is slow on purpose: without a good link nobody can make the panel work.
		if _, err := db.FindInvitation(request.Context(), systemPool, body.Token); err != nil {
			peopleError(response, err)
			return
		}
		hash, err := auth.HashPassword(body.Password)
		if err != nil {
			http.Error(response, "the password is not valid", http.StatusBadRequest)
			return
		}
		if err := db.AcceptInvitation(request.Context(), systemPool, body.Token, name, hash); err != nil {
			peopleError(response, err)
			return
		}
		writeJSON(response, map[string]any{})
	}
}
