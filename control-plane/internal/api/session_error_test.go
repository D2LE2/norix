package api

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The panel signs the user out with Unauthenticated, so a database that is down must not answer that.
func TestSessionErrorIsNotAnOutage(t *testing.T) {
	none := fmt.Errorf("session inactive: %w", pgx.ErrNoRows)
	if got := connect.CodeOf(sessionError(none, none)); got != connect.CodeUnauthenticated {
		t.Errorf("ended session: %v", got)
	}
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = AuthService{systemPool: pool}.RenewSession(context.Background(), &paasv1.RenewSessionRequest{Token: "token"})
	if got := connect.CodeOf(err); got != connect.CodeUnavailable {
		t.Errorf("no database: %v", err)
	}
}
