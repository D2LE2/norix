package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
)

// The programs in the background (#394). The node has them, and not PostgreSQL: they end with the sandbox.

// onSandbox opens an operation in a sandbox that somebody can change and use.
func (service SandboxService) onSandbox(ctx context.Context, id string, operation sandboxOperation) (sandboxStream, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return sandboxStream{}, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, id)
	if err != nil {
		return sandboxStream{}, err
	}
	return openSandbox(ctx, service.pool, item, operation)
}

func (service SandboxService) sandboxProcesses(ctx context.Context, id string) ([]*paasv1.SandboxProcess, error) {
	stream, err := service.onSandbox(ctx, id, sandboxOperation{Op: "programs"})
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	text, _, err := sandboxOutput(ctx, stream, 4<<20)
	if err == nil {
		_, err = stream.Outcome(ctx)
	}
	if err != nil {
		return nil, err
	}
	var list struct {
		Programs []struct {
			ID      string
			Command []string
			Started int64
			Running bool
			Code    int32
			End     int64
		}
	}
	if err := json.Unmarshal(text, &list); err != nil {
		return nil, err
	}
	processes := make([]*paasv1.SandboxProcess, 0, len(list.Programs))
	for _, it := range list.Programs {
		// A program inside can say anything in its command.
		for i := range it.Command {
			it.Command[i] = strings.ToValidUTF8(it.Command[i], "\uFFFD")
		}
		processes = append(processes, &paasv1.SandboxProcess{Id: it.ID, Command: it.Command, StartedAt: it.Started, Running: it.Running, ExitCode: it.Code, OutputBytes: it.End})
	}
	return processes, nil
}

func (service SandboxService) ListSandboxProcesses(ctx context.Context, request *paasv1.ListSandboxProcessesRequest) (*paasv1.ListSandboxProcessesResponse, error) {
	processes, err := service.sandboxProcesses(ctx, request.GetId())
	if err != nil {
		return nil, sandboxError("list the processes", err)
	}
	return &paasv1.ListSandboxProcessesResponse{Processes: processes}, nil
}

func (service SandboxService) StartSandboxProcess(ctx context.Context, request *paasv1.StartSandboxProcessRequest) (*paasv1.StartSandboxProcessResponse, error) {
	if len(request.GetCommand()) == 0 {
		return nil, sandboxError("start a process", db.SandboxProblemf(db.SandboxInvalid, "the command is missing"))
	}
	if err := db.CheckSandboxVariables(request.GetEnv()); err != nil {
		return nil, sandboxError("start a process", err)
	}
	random := make([]byte, 16)
	_, _ = rand.Read(random)
	id := hex.EncodeToString(random)
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err == nil {
		err = service.holdCommand(ctx, item, request.GetCommand(), request.GetCwd(), request.GetEnv())
	}
	if err != nil {
		return nil, sandboxError("start a process", err)
	}
	stream, err := service.onSandbox(ctx, request.GetId(), sandboxOperation{
		Op: "exec", Session: id, Background: true, Logged: true, Command: request.GetCommand(), Env: request.GetEnv(), Cwd: request.GetCwd(),
	})
	if err != nil {
		return nil, sandboxError("start a process", err)
	}
	defer stream.Close()
	// The first thing that comes says that the node has it. It goes on when this stream closes.
	if _, err := stream.Next(ctx); err != nil {
		if errors.Is(err, io.EOF) {
			_, err = stream.Outcome(ctx)
		}
		if err != nil {
			return nil, sandboxError("start a process", sandboxStreamError(err))
		}
	}
	processes, err := service.sandboxProcesses(ctx, request.GetId())
	if err != nil {
		return nil, sandboxError("start a process", err)
	}
	for _, process := range processes {
		if process.GetId() == id {
			return &paasv1.StartSandboxProcessResponse{Process: process}, nil
		}
	}
	return nil, sandboxError("start a process", db.SandboxProblemf(db.SandboxNotRunning, "the sandbox stopped before the process started"))
}

func (service SandboxService) FollowSandboxProcess(ctx context.Context, request *paasv1.FollowSandboxProcessRequest, out paasv1connect.SandboxServiceFollowSandboxProcessServerStream) error {
	if request.GetProcessId() == "" || !sandboxSession.MatchString(request.GetProcessId()) || request.GetFrom() < 0 {
		return sandboxError("follow a process", db.SandboxProblemf(db.SandboxInvalid, "process_id has to be one of ListSandboxProcesses, and from cannot be negative"))
	}
	end := int64(-1)
	if request.GetNoWait() {
		processes, err := service.sandboxProcesses(ctx, request.GetId())
		if err != nil {
			return sandboxError("follow a process", err)
		}
		for _, process := range processes {
			if process.GetId() == request.GetProcessId() && process.GetRunning() {
				end = process.GetOutputBytes()
			}
		}
	}
	from := uint64(request.GetFrom())
	stream, err := service.onSandbox(ctx, request.GetId(), sandboxOperation{Op: "exec", Session: request.GetProcessId(), Background: true, Seen: &from})
	if err != nil {
		return sandboxError("follow a process", err)
	}
	defer stream.Close()
	at := int64(0)
	for {
		if end >= 0 && at >= end {
			return nil
		}
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sandboxError("follow a process", sandboxStreamError(err))
		}
		event := &paasv1.FollowSandboxProcessResponse{Event: &paasv1.FollowSandboxProcessResponse_Output{Output: chunk.Data}}
		if chunk.Channel == sandboxhub.Note {
			var note struct{ At int64 }
			if err := json.Unmarshal(chunk.Data, &note); err != nil {
				return sandboxError("follow a process", err)
			}
			at, event.Event = note.At, &paasv1.FollowSandboxProcessResponse_At{At: note.At}
		} else {
			at += int64(len(chunk.Data))
		}
		if err := out.Send(event); err != nil {
			return err
		}
	}
	outcome, err := stream.Outcome(ctx)
	if err != nil {
		return sandboxError("follow a process", err)
	}
	return out.Send(&paasv1.FollowSandboxProcessResponse{Event: &paasv1.FollowSandboxProcessResponse_Exit{Exit: &paasv1.SandboxExit{Code: outcome.Code}}})
}

var sandboxSignals = map[string]int32{"": 15, "TERM": 15, "HUP": 1, "INT": 2, "QUIT": 3, "KILL": 9, "USR1": 10, "USR2": 12}

func (service SandboxService) SignalSandboxProcess(ctx context.Context, request *paasv1.SignalSandboxProcessRequest) (*paasv1.SignalSandboxProcessResponse, error) {
	signal, ok := sandboxSignals[strings.TrimPrefix(strings.ToUpper(request.GetSignal()), "SIG")]
	if !ok {
		return nil, sandboxError("signal a process", db.SandboxProblemf(db.SandboxInvalid, "the signal has to be TERM, INT, HUP, QUIT, USR1, USR2 or KILL"))
	}
	stream, err := service.onSandbox(ctx, request.GetId(), sandboxOperation{Op: "signal", Session: request.GetProcessId(), Signal: signal})
	if err == nil {
		defer stream.Close()
		_, err = stream.Outcome(ctx)
	}
	if err != nil {
		return nil, sandboxError("signal a process", err)
	}
	return &paasv1.SignalSandboxProcessResponse{}, nil
}
