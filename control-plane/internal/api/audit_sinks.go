package api

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AuditService says where the audit log goes (#485). Only owners and admins see it.
type AuditService struct{ pool *pgxpool.Pool }

var _ paasv1connect.AuditServiceHandler = AuditService{}

func NewAuditService(pool *pgxpool.Pool) AuditService { return AuditService{pool: pool} }

func auditSinkFailure(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrAuditSinkNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, db.ErrAuditSink):
		return invalidArgument(err.Error())
	default:
		return internalError(operation, err)
	}
}

func auditSinkToProto(s db.AuditSink) *paasv1.AuditSink {
	out := &paasv1.AuditSink{Id: s.ID, Name: s.Name, Kind: s.Kind, Target: s.Target, Enabled: s.Enabled, Sent: s.Sent, Waiting: s.Waiting, LastError: s.LastError}
	if s.OldestWaiting != nil {
		out.OldestWaitingAt = s.OldestWaiting.Unix()
	}
	if s.LastSentAt != nil {
		out.LastSentAt = s.LastSentAt.Unix()
	}
	return out
}

func (service AuditService) ListAuditEvents(ctx context.Context, request *paasv1.ListAuditEventsRequest) (*paasv1.ListAuditEventsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	events, more, err := db.ListAuditPage(ctx, service.pool, identity.OrganizationID, request.GetBeforeId())
	if err != nil {
		return nil, internalError("list the audit log", err)
	}
	out := &paasv1.ListAuditEventsResponse{More: more}
	for _, e := range events {
		out.Events = append(out.Events, &paasv1.AuditEvent{
			Id: e.ID, At: e.At.Unix(), ActorEmail: e.ActorEmail, ActorName: e.ActorName, Action: e.Action,
			ResourceType: e.ResourceType, ResourceId: e.ResourceID, ResourceName: e.ResourceName,
		})
	}
	return out, nil
}

func (service AuditService) ListAuditSinks(ctx context.Context, _ *paasv1.ListAuditSinksRequest) (*paasv1.ListAuditSinksResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	sinks, err := db.ListAuditSinks(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, auditSinkFailure("list the audit sinks", err)
	}
	out := &paasv1.ListAuditSinksResponse{}
	for _, sink := range sinks {
		out.Sinks = append(out.Sinks, auditSinkToProto(sink))
	}
	return out, nil
}

func (service AuditService) SaveAuditSink(ctx context.Context, request *paasv1.SaveAuditSinkRequest) (*paasv1.SaveAuditSinkResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	in := request.GetSink()
	sink, secret, err := db.SaveAuditSink(ctx, service.pool, identity.OrganizationID, db.AuditSink{
		ID: in.GetId(), Name: in.GetName(), Kind: in.GetKind(), Enabled: in.GetEnabled(),
		Config: db.AuditSinkConfig{
			Address: request.GetAddress(), Bucket: request.GetBucket(), Prefix: request.GetPrefix(), Region: request.GetRegion(),
			AccessKeyID: request.GetAccessKeyId(), SecretKey: request.GetSecretAccessKey(),
		},
	}, actorOf(identity))
	if err != nil {
		return nil, auditSinkFailure("save the audit sink", err)
	}
	return &paasv1.SaveAuditSinkResponse{Sink: auditSinkToProto(sink), SigningSecret: secret}, nil
}

func (service AuditService) DeleteAuditSink(ctx context.Context, request *paasv1.DeleteAuditSinkRequest) (*paasv1.DeleteAuditSinkResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.DeleteAuditSink(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity)); err != nil {
		return nil, auditSinkFailure("delete the audit sink", err)
	}
	return &paasv1.DeleteAuditSinkResponse{}, nil
}
