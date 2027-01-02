package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func WithAuthentication(systemPool *pgxpool.Pool) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if isPublicProcedure(spec.Procedure) {
				return next(ctx, spec, stream)
			}
			// Only /mcp puts it there: a request from outside cannot.
			if assistant, ok := ctx.Value(assistantContextKey{}).(auth.SessionIdentity); ok {
				return asIdentity(ctx, assistant, next, spec, stream)
			}
			callInfo, ok := connect.CallInfoForServerContext(ctx)
			if !ok {
				return connect.NewError(connect.CodeUnauthenticated, "authentication context unavailable")
			}
			authorization := callInfo.RequestHeader().Get("Authorization")
			if !strings.HasPrefix(authorization, "Bearer ") {
				return connect.NewError(connect.CodeUnauthenticated, "Bearer token required")
			}
			token := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
			hash := auth.HashSessionToken(token)

			if isAgentProcedure(spec.Procedure) {
				node, err := agentNode(ctx, systemPool, hash)
				if err != nil {
					return err
				}
				return next(contextWithNode(ctx, node), spec, stream)
			}

			identity, err := findSessionFor(ctx, systemPool, spec.Procedure, hash)
			if err != nil {
				// Personal access tokens (#22) use the same Bearer header.
				patIdentity, patErr := db.FindIdentityByPATHash(ctx, systemPool, hash)
				if patErr != nil {
					return sessionError(err, patErr)
				}
				identity = patIdentity
			}
			return asIdentity(ctx, identity, next, spec, stream)
		}
	}
}

// agentNode returns the node of a credential.
func agentNode(ctx context.Context, systemPool *pgxpool.Pool, hash []byte) (db.Node, error) {
	node, err := db.FindNodeByTokenHash(ctx, systemPool, hash)
	fp, hasCert := ClientCertFingerprintFromContext(ctx)
	if err != nil && hasCert {
		// Optional mTLS: authenticate by client-cert fingerprint (#13).
		node, err = db.FindNodeByClientCertSHA256(ctx, systemPool, fp)
	}
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return node, internalError("look up node", err)
		}
		return node, connect.NewError(connect.CodeUnauthenticated, "node credential is invalid")
	}
	if AgentMTLSRequired() {
		if !hasCert || !node.ClientCertConfigured {
			return node, connect.NewError(connect.CodeUnauthenticated, "agent mTLS client certificate required")
		}
		// Fingerprint must match the node bound to this credential.
		bound, err := db.FindNodeByClientCertSHA256(ctx, systemPool, fp)
		if err != nil || bound.ID != node.ID {
			return node, connect.NewError(connect.CodeUnauthenticated, "agent mTLS client certificate mismatch")
		}
	}
	return node, nil
}

func asIdentity(ctx context.Context, identity auth.SessionIdentity, next connect.ServerFunc, spec connect.Spec, stream connect.ServerStream) error {
	if identity.ReadOnly && !isReadProcedure(spec.Procedure) {
		return connect.NewError(connect.CodePermissionDenied, errReadOnlyToken.Error())
	}
	return next(contextWithSession(ctx, identity), spec, stream)
}

// sessionError tells a session that has ended from a database that does not answer. Clients sign the
// user out only with the first one.
func sessionError(lookups ...error) error {
	for _, err := range lookups {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.Error("look up session", "error", err)
			return connect.NewError(connect.CodeUnavailable, "could not check the session, try again")
		}
	}
	return connect.NewError(connect.CodeUnauthenticated, "session is invalid or expired")
}

func isPublicProcedure(procedure string) bool {
	switch procedure {
	case "/v1.AuthService/Login",
		"/v1.AuthService/GetBootstrapStatus",
		"/v1.AuthService/CreateInitialAdmin",
		"/v1.AgentService/EnrollNode":
		return true
	default:
		return false
	}
}

var errReadOnlyToken = errors.New("this access token can only look, not change anything")

// isReadProcedure says what a read-only token can call. A new method that is not a List, a Get or a
// Query stays closed until someone adds it here.
func isReadProcedure(procedure string) bool {
	method := procedure[strings.LastIndex(procedure, "/")+1:]
	for _, prefix := range []string{"List", "Get", "Query"} {
		if strings.HasPrefix(method, prefix) {
			return true
		}
	}
	return method == "StreamLogs" || method == "WatchSandboxEvents"
}

func isAgentProcedure(procedure string) bool {
	switch procedure {
	case "/v1.AgentService/Heartbeat",
		"/v1.AgentService/WatchDesired",
		"/v1.AgentService/ReportObserved",
		"/v1.AgentService/ReportBuild",
		"/v1.AgentService/ReportEdge",
		"/v1.AgentService/ReportNetwork",
		"/v1.AgentService/ReportWasm",
		"/v1.AgentService/ReportComposeStack",
		"/v1.AgentService/VolumeUploadPart",
		"/v1.AgentService/GitToken",
		"/v1.AgentService/ReportVolumeOperation",
		"/v1.AgentService/ReportJobRun",
		"/v1.AgentService/ImagesToKeep",
		"/v1.AgentService/ReportImageCleanup",
		"/v1.AgentService/LogDrainPlan",
		"/v1.AgentService/AskSandboxHold",
		"/v1.AgentService/SaveSandboxRecording",
		"/v1.AgentService/StartModelCall",
		"/v1.AgentService/EndModelCall",
		"/v1.AgentService/IdentityTokens",
		"/v1.AgentService/ReportLogDrains",
		"/v1.AgentService/ConnectStream":
		return true
	default:
		return false
	}
}
