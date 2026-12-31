package api

import (
	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
)

func requireSession(identity auth.SessionIdentity, ok bool) error {
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, "authenticated session required")
	}
	return nil
}

// requirePerson refuses an access token, also one that can do everything: with a stolen one, nobody can get an
// access that stays when it is revoked.
func requirePerson(identity auth.SessionIdentity) error {
	if identity.Token {
		return connect.NewError(connect.CodePermissionDenied, "an access token cannot do this: sign in to the panel")
	}
	return nil
}

func requireMutator(identity auth.SessionIdentity) error {
	switch identity.Role {
	case "owner", "admin":
		return nil
	default:
		return connect.NewError(connect.CodePermissionDenied, "owner or admin role required")
	}
}

// requireOwner is for what can stop many apps at once.
func requireOwner(identity auth.SessionIdentity) error {
	if identity.Role != "owner" {
		return connect.NewError(connect.CodePermissionDenied, "owner role required")
	}
	return nil
}
