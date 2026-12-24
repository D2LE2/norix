package api

import (
	"errors"
	"log/slog"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// invalidTextRepresentation is what Postgres answers to an id that is not a UUID.
const invalidTextRepresentation = "22P02"

func internalError(operation string, err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == invalidTextRepresentation {
		return connect.NewError(connect.CodeInvalidArgument, "invalid id")
	}
	slog.Error("request failed", "operation", operation, "error", err)
	return connect.NewError(connect.CodeInternal, "internal error")
}

// invalidArgument sends message to the client. Many callers pass err.Error(), so a database error
// is caught here: it means nothing to the user and shows internals (#292).
func invalidArgument(message string) error {
	if strings.Contains(message, "(SQLSTATE "+invalidTextRepresentation+")") {
		return connect.NewError(connect.CodeInvalidArgument, "invalid id")
	}
	if strings.Contains(message, "(SQLSTATE ") {
		return internalError("invalid argument", errors.New(message))
	}
	return connect.NewError(connect.CodeInvalidArgument, message)
}

// placementFailedPrecondition maps scheduler / runtime placement errors, and changes that the
// state of the resource does not allow (#293), to FailedPrecondition so clients see the real
// reason instead of "internal error".
// Returns nil when err is not a placement failure.
func placementFailedPrecondition(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, db.ErrWorkloadDeleting) || errors.Is(err, db.ErrWorkloadNotOrphaned) || errors.Is(err, db.ErrProjectNotEmpty) {
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	msg := err.Error()
	if strings.Contains(msg, "unschedulable") ||
		strings.Contains(msg, "no feasible") ||
		strings.Contains(msg, "no online") ||
		strings.Contains(msg, "no runtime") ||
		strings.Contains(msg, "no nodes enrolled") {
		return connect.NewError(connect.CodeFailedPrecondition, msg)
	}
	return nil
}
