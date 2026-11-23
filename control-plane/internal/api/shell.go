package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	paasv1 "github.com/xiron902224/norix/control-plane/internal/gen/v1"
	"github.com/xiron902224/norix/control-plane/internal/db"
	"github.com/xiron902224/norix/control-plane/internal/shellhub"
)

func newShellSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (service AgentService) GetNodeShellFeatures(_ context.Context, _ *paasv1.GetNodeShellFeaturesRequest) (*paasv1.GetNodeShellFeaturesResponse, error) {
	return &paasv1.GetNodeShellFeaturesResponse{
		Enabled:            shellhub.Enabled(),
		HostShellEnabled:   shellhub.HostShellEnabled(),
		IdleTtlSeconds:     int32(shellhub.DefaultIdleTTL / time.Second),
		MaxSessionsPerNode: int32(shellhub.DefaultMaxPerNode),
	}, nil
}

func (service AgentService) OpenNodeShell(ctx context.Context, request *paasv1.OpenNodeShellRequest) (*paasv1.OpenNodeShellResponse, error) {
	if !shellhub.Enabled() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "web shell disabled (set NORIX_WEB_SHELL=1)")
	}
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}

	nodeID := strings.TrimSpace(request.GetNodeId())
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "node_id is required")
	}
	mode := strings.ToLower(strings.TrimSpace(request.GetMode()))
	if mode == "" {
		mode = shellhub.ModeWorkload
	}
	if mode != shellhub.ModeWorkload && mode != shellhub.ModeHost {
		return nil, connect.NewError(connect.CodeInvalidArgument, "mode must be workload or host")
	}
	if mode == shellhub.ModeHost && !shellhub.HostShellEnabled() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "host shell disabled (set NORIX_NODE_HOST_SHELL=1)")
	}

	shellPath := shellhub.AllowlistedShell(request.GetShell())
	if shellPath == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "shell binary is not allowlisted")
	}

	nodes, err := db.ListNodes(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, internalError("list nodes", err)
	}
	var node *db.Node
	for i := range nodes {
		if nodes[i].ID == nodeID {
			node = &nodes[i]
			break
		}
	}
	if node == nil {
		return nil, connect.NewError(connect.CodeNotFound, "node not found")
	}

	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if mode == shellhub.ModeWorkload {
		if workloadID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "workload_id is required for workload mode")
		}
		wl, err := db.GetWorkload(ctx, service.pool, identity.OrganizationID, workloadID)
		if err != nil {
			return nil, connect.NewError(connect.CodeNotFound, "workload not found")
		}
		if wl.AssignedNodeID != "" && wl.AssignedNodeID != nodeID {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "workload is not assigned to this node")
		}
		reported := false
		for _, id := range node.ReportedWorkloadIDs {
			if id == workloadID {
				reported = true
				break
			}
		}
		if wl.AssignedNodeID == "" && !reported && !node.IsLocal {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "workload is not running on this node")
		}
	}

	if shellhub.Default.CountForNode(nodeID) >= shellhub.DefaultMaxPerNode {
		return nil, connect.NewError(connect.CodeResourceExhausted, "too many shell sessions on this node")
	}
	if shellhub.Default.CountForOrg(identity.OrganizationID) >= shellhub.DefaultMaxPerOrg {
		return nil, connect.NewError(connect.CodeResourceExhausted, "too many shell sessions in this organization")
	}

	sessionID, err := newShellSessionID()
	if err != nil {
		return nil, internalError("session id", err)
	}
	cols := uint16(request.GetCols())
	rows := uint16(request.GetRows())
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	expires := time.Now().UTC().Add(shellhub.DefaultIdleTTL)
	sess := &shellhub.Session{
		ID:             sessionID,
		OrganizationID: identity.OrganizationID,
		NodeID:         nodeID,
		WorkloadID:     workloadID,
		Mode:           mode,
		Shell:          shellPath,
		UserID:         identity.UserID,
		UserEmail:      identity.Email,
		Cols:           cols,
		Rows:           rows,
		CreatedAt:      time.Now().UTC(),
		ExpiresAt:      expires,
	}
	if err := shellhub.Default.Create(sess); err != nil {
		return nil, internalError("create shell session", err)
	}

	_ = db.RecordAudit(ctx, service.pool, identity.OrganizationID, "shell.open", "node", nodeID, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}, map[string]string{
		"session_id":  sessionID,
		"mode":        mode,
		"workload_id": workloadID,
		"shell":       shellPath,
	})

	return &paasv1.OpenNodeShellResponse{
		SessionId:     sessionID,
		WebsocketPath: "/api/shell/ws?session_id=" + sessionID,
		ExpiresAt:     expires.Format(time.RFC3339),
		Mode:          mode,
	}, nil
}

func (service AgentService) CloseNodeShell(ctx context.Context, request *paasv1.CloseNodeShellRequest) (*paasv1.CloseNodeShellResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(request.GetSessionId())
	if sessionID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "session_id is required")
	}
	sess, ok := shellhub.Default.Get(sessionID)
	if !ok {
		return &paasv1.CloseNodeShellResponse{}, nil
	}
	if sess.OrganizationID != identity.OrganizationID {
		return nil, connect.NewError(connect.CodePermissionDenied, "session not found")
	}
	shellhub.Default.Close(sessionID)
	_ = db.RecordAudit(ctx, service.pool, identity.OrganizationID, "shell.close", "node", sess.NodeID, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}, map[string]string{"session_id": sessionID})
	return &paasv1.CloseNodeShellResponse{}, nil
}
