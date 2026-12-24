package api

import (
	"errors"
	"log/slog"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func internalError(operation string, err error) error {
	slog.Error("request failed", "operation", operation, "error", err)
	return connect.NewError(connect.CodeInternal, "internal error")
}

func invalidArgument(message string) error {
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
