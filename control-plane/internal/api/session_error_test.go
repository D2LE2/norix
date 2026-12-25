package api

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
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

// The right password with the database down is not a wrong password, and a node keeps its credential.
func TestTheDatabaseIsDown(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = AuthService{systemPool: pool, attempts: newAuthAttempts()}.Login(context.Background(), &paasv1.LoginRequest{Email: "a@example.com", Password: "right"})
	if got := connect.CodeOf(err); got != connect.CodeUnavailable {
		t.Errorf("sign in: %v", err)
	}
	_, err = db.FindNodeByTokenHash(context.Background(), pool, []byte("token"))
	if got := connect.CodeOf(internalError("look up node", err)); errors.Is(err, pgx.ErrNoRows) || got != connect.CodeUnavailable {
		t.Errorf("node: %v", err)
	}
}
