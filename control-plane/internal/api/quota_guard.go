package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// requireNodeInHostedMode refuses what would wait for ever: in hosted mode the server of the panel does
// not take it (#677).
func requireNodeInHostedMode(ctx context.Context, pool *pgxpool.Pool, organizationID string) error {
	if !db.HostedMode() {
		return nil
	}
	if _, err := db.PickOnlineNode(ctx, pool, organizationID); err != nil {
		if mapped := placementFailedPrecondition(err); mapped != nil {
			return mapped
		}
		return internalError("look for a node", err)
	}
	return nil
}

func failedPrecondition(message string) error {
	return connect.NewError(connect.CodeFailedPrecondition, message)
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func enforceProjectQuota(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID string, delta db.QuotaDelta) error {
	if projectID == "" {
		return invalidArgument("project id is required")
	}
	if err := db.CheckProjectQuota(ctx, pool, organizationID, projectID, delta); err != nil {
		if strings.Contains(err.Error(), "exceeded") {
			return failedPrecondition(err.Error())
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return connect.NewError(connect.CodeNotFound, "project not found")
		}
		return internalError("quota check", err)
	}
	return nil
}

// WithQuotaInterceptor reserves quota-sensitive RPCs for future request decoding; handlers call enforceProjectQuota.
func WithQuotaInterceptor(pool *pgxpool.Pool) connect.ServerInterceptor {
	_ = pool
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			return next(ctx, spec, stream)
		}
	}
}
