package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// SetWorkloadIdle makes an app stop when nobody visits it, or always be on (#357).
func (service WorkloadService) SetWorkloadIdle(ctx context.Context, request *paasv1.SetWorkloadIdleRequest) (*paasv1.SetWorkloadIdleResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	seconds := request.GetSeconds()
	if seconds != 0 && (seconds < db.MinIdleSeconds || seconds > db.MaxIdleSeconds) {
		return nil, invalidArgument(fmt.Sprintf("the time without visits goes from %d to %d seconds; 0 is always on", db.MinIdleSeconds, db.MaxIdleSeconds))
	}
	deploy, err := db.SetWorkloadIdle(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), seconds, actorOf(identity))
	if err != nil {
		return nil, idleFailure("change when the app stops", err)
	}
	if deploy {
		// The port of the app changes hands, and that needs another container.
		workload, err := db.GetWorkload(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId())
		if err != nil {
			return nil, internalError("load workload", err)
		}
		if _, _, err := db.DeployWorkloadReplicas(ctx, service.pool, identity.OrganizationID, workload.ID, workload.ContainerPort, actorOf(identity)); err != nil {
			if mapped := placementFailedPrecondition(err); mapped != nil {
				return nil, mapped
			}
			return nil, internalError("deploy the app", err)
		}
	}
	NotifyDesiredChanged("")
	return &paasv1.SetWorkloadIdleResponse{Idle: &paasv1.WorkloadIdle{Seconds: seconds}}, nil
}

// WakeWorkload does what a visit does.
func (service WorkloadService) WakeWorkload(ctx context.Context, request *paasv1.WakeWorkloadRequest) (*paasv1.WakeWorkloadResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.WakeWorkload(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), actorOf(identity)); err != nil {
		return nil, idleFailure("wake the app", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.WakeWorkloadResponse{}, nil
}

func idleFailure(what string, err error) error {
	switch {
	case errors.Is(err, db.ErrIdle), errors.Is(err, db.ErrWorkloadDeleting):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	case strings.Contains(err.Error(), "workload not found"), strings.Contains(err.Error(), "invalid input syntax for type uuid"):
		return connect.NewError(connect.CodeNotFound, "workload not found")
	}
	return internalError(what, err)
}

func observedIdle(in *paasv1.ObservedIdle) *db.ObservedIdle {
	if in == nil {
		return nil
	}
	return &db.ObservedIdle{
		State: in.GetState(), Since: in.GetSince(), LastVisitAt: in.GetLastVisitAt(),
		WakesToday: in.GetWakesToday(), LastWakeMs: in.GetLastWakeMs(), Error: in.GetError(),
	}
}

// addIdle puts the option of the app, and its state in words that are not the ones of an app that runs.
func addIdle(workload *paasv1.Workload, idle db.WorkloadIdle) {
	workload.Idle = &paasv1.WorkloadIdle{
		Seconds: idle.Seconds, Blocked: idle.Blocked, State: idle.State, Since: idle.Since, LastVisitAt: idle.LastVisitAt,
		WakesToday: idle.WakesToday, LastWakeMs: idle.LastWakeMs, Error: idle.Error,
	}
	if workload.Status != "running" {
		return
	}
	switch idle.State {
	case "asleep", "waking":
		workload.Status = idle.State
	case "failed":
		workload.Status, workload.LastError = idle.State, idle.Error
	}
}
