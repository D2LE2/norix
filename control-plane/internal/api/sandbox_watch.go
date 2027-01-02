package api

import (
	"context"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
)

const (
	watchEvery = time.Second
	// A proxy closes what says nothing.
	watchAlive = 15 * time.Second
	// Then who asks has to prove again who it is.
	watchTime = time.Hour
	// Two transactions can end in another order than the one of their events.
	watchOrder = 5 * time.Second
	// Of an organization, in this panel.
	mostWatchers = 50
)

var watchers = struct {
	sync.Mutex
	of map[string]int
}{of: map[string]int{}}

func startWatching(org string) bool {
	watchers.Lock()
	defer watchers.Unlock()
	if watchers.of[org] >= mostWatchers {
		return false
	}
	watchers.of[org]++
	return true
}

func stopWatching(org string) {
	watchers.Lock()
	defer watchers.Unlock()
	if watchers.of[org]--; watchers.of[org] <= 0 {
		delete(watchers.of, org)
	}
}

// WatchSandboxEvents says what happens to the sandboxes while it happens (#443).
func (service SandboxService) WatchSandboxEvents(ctx context.Context, request *paasv1.WatchSandboxEventsRequest, out paasv1connect.SandboxServiceWatchSandboxEventsServerStream) error {
	identity, err := service.reader(ctx)
	if err != nil {
		return err
	}
	org, id := identity.OrganizationID, request.GetId()
	if id != "" {
		if _, err := db.GetSandbox(ctx, service.pool, org, id); err != nil {
			return sandboxError("watch a sandbox", err)
		}
	}
	if !startWatching(org) {
		return connect.NewError(connect.CodeResourceExhausted, "too many connections look at the events of this organization: close one")
	}
	defer stopWatching(org)
	after := request.GetAfter()
	if after == 0 {
		if after, err = db.LastSandboxEvent(ctx, service.pool, org); err != nil {
			return sandboxError("watch a sandbox", err)
		}
	}
	after = max(after, 0)
	if err := out.Send(&paasv1.WatchSandboxEventsResponse{After: after}); err != nil {
		return err
	}
	// It looks again at the newest ones, and does not send them twice.
	from, sent, last := after, map[int64]time.Time{}, time.Now()
	for start := time.Now(); time.Since(start) < watchTime; {
		events, err := db.SandboxEventsAfter(ctx, service.pool, org, id, from)
		if err != nil {
			return sandboxError("watch a sandbox", err)
		}
		more := false
		for _, it := range events {
			if _, ok := sent[it.ID]; ok {
				continue
			}
			more = true
			after, last, sent[it.ID] = max(after, it.ID), time.Now(), time.Now()
			if err := out.Send(&paasv1.WatchSandboxEventsResponse{
				Event:     &paasv1.SandboxEvent{Id: it.ID, Kind: it.Kind, Detail: it.Detail, CreatedAt: it.CreatedAt.Unix()},
				SandboxId: it.SandboxID, SandboxName: it.SandboxName, After: after,
			}); err != nil {
				return err
			}
			if id != "" && (it.Kind == db.SandboxDeleted || it.Kind == db.SandboxExpired) {
				return nil
			}
		}
		for _, it := range events {
			if time.Since(it.CreatedAt) > watchOrder {
				from = max(from, it.ID)
			}
		}
		if len(events) == db.SandboxEventsAtOnce {
			from = events[len(events)-1].ID
		}
		for event := range sent {
			if event <= from {
				delete(sent, event)
			}
		}
		if more {
			continue
		}
		if time.Since(last) > watchAlive {
			last = time.Now()
			if err := out.Send(&paasv1.WatchSandboxEventsResponse{After: after}); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(watchEvery):
		}
	}
	return nil
}
