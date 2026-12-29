package api

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"syscall"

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
	if message := alreadyInUse(err.Error()); message != "" {
		return connect.NewError(connect.CodeAlreadyExists, message)
	}
	slog.Error("request failed", "operation", operation, "error", err)
	if databaseDown(err) {
		return connect.NewError(connect.CodeUnavailable, "the database does not answer, try again")
	}
	return connect.NewError(connect.CodeInternal, "internal error")
}

// alreadyInUse explains a repeated name or domain (#585). Other unique constraints are not
// something that the user typed, so they give "". It reads the text because invalidArgument has no error.
func alreadyInUse(message string) string {
	switch {
	case !strings.Contains(message, "(SQLSTATE 23505)"):
		return ""
	case strings.Contains(message, `_name_key"`):
		return "this name is already in use, choose another one"
	case strings.Contains(message, `_hostname_key"`):
		return "this domain is already in use"
	}
	return ""
}

// databaseDown is true when PostgreSQL is starting, stopping or out of reach: the request was fine.
func databaseDown(err error) bool {
	var connection *pgconn.ConnectError
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		// 57P01-57P03: shutting down, crashed, starting. 08: connection exception.
		return strings.HasPrefix(pg.Code, "57P0") || strings.HasPrefix(pg.Code, "08")
	}
	return errors.As(err, &connection) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)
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
	var variables *db.VariablesError
	if errors.As(err, &variables) {
		return connect.NewError(connect.CodeFailedPrecondition, variables.Error())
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
