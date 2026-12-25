package api

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDatabaseErrorsNeverReachTheClient(t *testing.T) {
	badID := &pgconn.PgError{Severity: "ERROR", Code: "22P02", Message: `invalid input syntax for type uuid: "x"`}
	starting := &pgconn.PgError{Severity: "FATAL", Code: "57P03", Message: "the database system is starting up"}
	other := &pgconn.PgError{Severity: "ERROR", Code: "23505", Message: `duplicate key value violates "nodes_pkey"`}
	for _, test := range []struct {
		name    string
		err     error
		code    connect.Code
		message string
	}{
		{"internal, bad id", internalError("op", fmt.Errorf("delete: %w", badID)), connect.CodeInvalidArgument, "invalid id"},
		{"internal, other", internalError("op", other), connect.CodeInternal, "internal error"},
		{"internal, database starting", internalError("op", fmt.Errorf("find user: %w", starting)), connect.CodeUnavailable, "try again"},
		{"argument, bad id", invalidArgument(fmt.Errorf("revoke: %w", badID).Error()), connect.CodeInvalidArgument, "invalid id"},
		{"argument, other", invalidArgument(other.Error()), connect.CodeInternal, "internal error"},
		{"argument, ours", invalidArgument(errors.New("key is required").Error()), connect.CodeInvalidArgument, "key is required"},
	} {
		if got := connect.CodeOf(test.err); got != test.code || !strings.Contains(test.err.Error(), test.message) {
			t.Errorf("%s: %v", test.name, test.err)
		}
	}
}
