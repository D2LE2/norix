package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
)

// sandboxTransferTime is what a node has to send or to get a copy.
const sandboxTransferTime = db.SandboxTransferTime

// How many sandboxes from a copy started where it was, and how many had to wait until a node got it (#428).
var sandboxCopyThere, sandboxCopyBrought atomic.Int64

// storeSnapshot sends a copy from its node to the S3 of the organization. The node asks for the address of each
// part when it has it, and the panel does not see the data.
func (service SandboxService) storeSnapshot(ctx context.Context, org string, copied db.SandboxSnapshot) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sandboxTransferTime)
	defer cancel()
	up, err := db.StartSandboxUpload(ctx, service.pool, org, copied.ID)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			up.Abort(ctx)
		}
	}()
	stream, err := sandboxhub.Default.Open(copied.NodeID, sandboxOperation{Op: "store", Snapshot: copied.ID, Key: up.Key, Container: copied.Tier != db.SandboxTierMicroVM})
	if err != nil {
		return sandboxStreamError(err)
	}
	defer stream.Close()
	var lines nodeLines
	var said struct {
		Part  int32
		Etags []string
		Bytes int64
	}
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sandboxStreamError(err)
		}
		whole, err := lines.add(chunk.Data)
		if err != nil {
			return err
		}
		for _, line := range whole {
			if err := json.Unmarshal(line, &said); err != nil {
				return errors.New("the node answers something else")
			}
			if len(said.Etags) > 0 {
				continue
			}
			address, err := up.Part(said.Part)
			if err != nil {
				return err
			}
			if err := stream.Send(ctx, []byte(address+"\n")); err != nil {
				return sandboxStreamError(err)
			}
		}
	}
	if _, err := (sandboxStream{stream, func() {}}).Outcome(ctx); err != nil {
		return err
	}
	if len(said.Etags) == 0 {
		return errors.New("the node did not say what it sent")
	}
	if err := up.End(ctx, service.pool, org, copied.ID, said.Etags, said.Bytes); err != nil {
		return err
	}
	done = true
	return nil
}

// nodeLines joins what comes in parts, and looks at each byte once.
type nodeLines struct{ rest []byte }

func (l *nodeLines) add(data []byte) (whole [][]byte, err error) {
	for {
		line, more, found := bytes.Cut(data, []byte("\n"))
		if len(l.rest)+len(line) > 4<<20 {
			return nil, errors.New("the node answers something else")
		}
		l.rest = append(l.rest, line...)
		if !found {
			return whole, nil
		}
		whole, l.rest, data = append(whole, l.rest), nil, more
	}
}

// bringSnapshot gives a copy to one node more, one that could start this sandbox. False: there is none.
func (service SandboxService) bringSnapshot(ctx context.Context, org string, sandbox db.Sandbox) (bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sandboxTransferTime)
	defer cancel()
	var failed error
	var tried []string
	for range 5 {
		fetch, err := db.StartSandboxFetch(ctx, service.pool, org, sandbox, sandboxhub.Default.Nodes(), tried)
		if err != nil || fetch == nil {
			return false, errors.Join(err, failed)
		}
		tried = append(tried, fetch.NodeID)
		tellSandboxNode(ctx, service.pool, org, fetch.NodeID)
		failed = func() error {
			stream, err := sandboxhub.Default.Open(fetch.NodeID, sandboxOperation{Op: "fetch", Snapshot: sandbox.SnapshotID, URL: fetch.URL, Key: fetch.Key, Container: fetch.Container})
			if err != nil {
				return sandboxStreamError(err)
			}
			defer stream.Close()
			_, err = sandboxStream{stream, func() {}}.Outcome(ctx)
			return err
		}()
		if err := db.EndSandboxFetch(ctx, service.pool, org, sandbox.SnapshotID, fetch.NodeID, failed == nil); err != nil {
			return false, err
		}
		if failed == nil {
			return true, nil
		}
		// Such as another processor, for a copy with its memory.
		slog.Warn("a node could not get a copy", "node", fetch.NodeName, "copy", sandbox.SnapshotID, "error", failed)
		failed = db.SandboxProblemf(db.SandboxStart, "the node %s could not get the copy: %s", fetch.NodeName, failed)
	}
	return false, failed
}

// spreadTemplate gives a template to all the nodes that can start it, when somebody uses it.
func (service SandboxService) spreadTemplate(ctx context.Context, org, id string) {
	t, err := db.GetSandboxTemplate(ctx, service.pool, org, id)
	if err != nil || !t.Outside || t.SnapshotID == "" {
		return
	}
	if used, err := db.TemplateIsUsed(ctx, service.pool, org, t.ProjectID, t.Name); err != nil || !used {
		return
	}
	_, wanted, err := service.complete(ctx, org, db.Sandbox{ProjectID: t.ProjectID, Name: t.Name, SnapshotID: t.SnapshotID})
	for more := err == nil; more; {
		if more, err = service.bringSnapshot(ctx, org, wanted); err != nil {
			slog.Warn("give a template to the nodes", "template", t.Label(), "error", err)
		}
	}
}
