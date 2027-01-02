package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gen/v1/paasv1connect"
	"github.com/D2LE2/norix/control-plane/internal/sandboxcode"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
)

const (
	usualCodeTime   = 300
	mostCodeOutputs = 100
	mostCodeBytes   = 20 << 20
	// A large output is a file in the sandbox. The kernel does not make a larger one.
	mostCodeFile = 16 << 20
)

// Two first pieces at once do not start two kernels.
var codeStarts sync.Map

type codeEvent = paasv1.StreamSandboxCodeResponse

// code runs a piece of code in the context of before, and sends what it does (#438).
func (service SandboxService) code(ctx context.Context, item db.Sandbox, request *paasv1.RunSandboxCodeRequest, send func(*codeEvent) error) error {
	language, name, err := sandboxcode.Find(request.GetLanguage(), request.GetContext())
	switch {
	case err != nil:
		return db.SandboxProblemf(db.SandboxInvalid, "%s", err)
	case request.GetCode() == "" && !request.GetRestart():
		return db.SandboxProblemf(db.SandboxInvalid, "the code is missing")
	case len(request.GetCode()) > maxSandboxStdin:
		return db.SandboxProblemf(db.SandboxInvalid, "the code has more than 1 MiB: write a file first")
	case request.GetTimeoutSeconds() < 0:
		return db.SandboxProblemf(db.SandboxInvalid, "timeout_seconds cannot be negative")
	}
	if request.GetRestart() {
		if _, _, err := service.small(ctx, item, sandboxOperation{Command: language.Stop(name)}, nil); err != nil {
			return err
		}
		if request.GetCode() == "" {
			return send(&codeEvent{Event: &paasv1.StreamSandboxCodeResponse_End{End: &paasv1.SandboxCodeEnd{}}})
		}
	}
	if err := service.holdCommand(ctx, item, []string{language.Name, request.GetCode()}, "", name); err != nil {
		return err
	}
	seconds := request.GetTimeoutSeconds()
	if seconds == 0 {
		seconds = usualCodeTime
	}
	random := make([]byte, 16)
	_, _ = rand.Read(random)
	mark := hex.EncodeToString(random)
	for starting := false; ; starting = true {
		run := codeRun{service: service, item: item, mark: mark, send: send}
		outcome, err := run.ask(ctx, language.Run(name, mark, starting), request.GetCode(), seconds)
		if err != nil {
			return err
		}
		switch {
		case outcome.Code == sandboxcode.NoLanguage:
			return db.SandboxProblemf(db.SandboxUnsupported, "this sandbox does not have %s: use the template %s, or install it", language.Name, map[string]string{"python": "python", "javascript": "node"}[language.Name])
		case outcome.Code == sandboxcode.NoKernel && !starting:
			if err := service.startCode(ctx, item, language, name); err != nil {
				return err
			}
			continue
		case outcome.Code == sandboxcode.NoKernel:
			return db.SandboxProblemf(db.SandboxStart, "%s does not start in this sandbox: does it have memory and disk?", language.Name)
		}
		service.saveCommand(ctx, item, []string{language.Name}, outcome)
		end := run.end
		if end == nil {
			end = &paasv1.SandboxCodeEnd{TimedOut: outcome.TimedOut, Lost: !outcome.TimedOut}
		}
		end.Cut = run.cut
		return send(&codeEvent{Event: &paasv1.StreamSandboxCodeResponse_End{End: end}})
	}
}

// startCode leaves the kernel of a context running.
func (service SandboxService) startCode(ctx context.Context, item db.Sandbox, language sandboxcode.Language, name string) error {
	key := item.ID + " " + name
	lock, _ := codeStarts.LoadOrStore(key, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer func() {
		codeStarts.Delete(key)
		lock.(*sync.Mutex).Unlock()
	}()
	// Somebody could start it while this waited.
	if _, outcome, err := service.small(ctx, item, sandboxOperation{Command: []string{"/bin/sh", "-c", `[ -S "$1" ]`, "code", sandboxcode.Folder + "/" + name + ".sock"}}, nil); err == nil && outcome.Code == 0 {
		// A kernel that ended leaves its socket. Nobody answers there, and then the new one takes its place.
		if _, outcome, err := service.small(ctx, item, sandboxOperation{Command: language.Run(name, "look", false)}, nil); err == nil && outcome.Code == 0 {
			return nil
		}
	}
	command, input := language.Install(name)
	if _, outcome, err := service.small(ctx, item, sandboxOperation{Command: command}, input); err != nil {
		return err
	} else if outcome.Code != 0 {
		return db.SandboxProblemf(db.SandboxStart, "the sandbox cannot write in /tmp, and its code needs it")
	}
	random := make([]byte, 16)
	_, _ = rand.Read(random)
	stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{Op: "exec", Session: hex.EncodeToString(random), Background: true, Command: language.Start(name)})
	if err != nil {
		return err
	}
	defer stream.Close()
	if _, err := stream.Next(ctx); err != nil && !errors.Is(err, io.EOF) { // The node has it.
		return sandboxStreamError(err)
	}
	return nil
}

// small runs something of Norix itself, and gives the start of its output.
func (service SandboxService) small(ctx context.Context, item db.Sandbox, operation sandboxOperation, input []byte) ([]byte, sandboxOutcome, error) {
	operation.Op, operation.TimeoutSeconds = "exec", 30
	stream, err := openSandbox(ctx, service.pool, item, operation)
	if err != nil {
		return nil, sandboxOutcome{}, err
	}
	defer stream.Close()
	go func() {
		if stream.Send(ctx, input) == nil {
			_ = stream.End()
		}
	}()
	stdout, _, err := sandboxOutput(ctx, stream, mostCodeFile)
	if err != nil {
		return nil, sandboxOutcome{}, err
	}
	outcome, err := stream.Outcome(ctx)
	return stdout, outcome, err
}

// codeRun is one piece of code.
type codeRun struct {
	service SandboxService
	item    db.Sandbox
	mark    string
	send    func(*codeEvent) error

	end            *paasv1.SandboxCodeEnd
	outputs, bytes int
	cut            bool
}

func (run *codeRun) ask(ctx context.Context, command []string, code string, seconds int32) (sandboxOutcome, error) {
	stream, err := openSandbox(ctx, run.service.pool, run.item, sandboxOperation{Op: "exec", Logged: true, Command: command, TimeoutSeconds: seconds})
	if err != nil {
		return sandboxOutcome{}, err
	}
	defer stream.Close()
	go func() {
		if stream.Send(ctx, []byte(code)) == nil {
			_ = stream.End()
		}
	}()
	reader := sandboxcode.NewReader(run.mark)
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sandboxOutcome{}, sandboxStreamError(err)
		}
		if chunk.Channel == sandboxhub.Stderr {
			err = run.send(&codeEvent{Event: &paasv1.StreamSandboxCodeResponse_Stderr{Stderr: chunk.Data}})
		} else {
			texts, events := reader.Read(chunk.Data)
			for i, text := range texts {
				if err = run.text(text); err == nil && i < len(events) {
					err = run.event(ctx, events[i], true)
				}
				if err != nil {
					break
				}
			}
		}
		if err != nil {
			return sandboxOutcome{}, err
		}
	}
	if err := run.text(reader.Rest()); err != nil {
		return sandboxOutcome{}, err
	}
	return stream.Outcome(ctx)
}

func (run *codeRun) text(text []byte) error {
	if len(text) == 0 {
		return nil
	}
	return run.send(&codeEvent{Event: &paasv1.StreamSandboxCodeResponse_Stdout{Stdout: text}})
}

func (run *codeRun) event(ctx context.Context, event sandboxcode.Event, files bool) error {
	switch {
	case event.File != "" && files:
		if !regexp.MustCompile("^" + run.mark + "-[0-9]{1,6}$").MatchString(event.File) {
			return nil // The code wrote it, and not the program of Norix.
		}
		data, _, err := run.service.small(ctx, run.item, sandboxOperation{Command: []string{"/bin/sh", "-c", `cat "$1"; rm -f "$1"`, "code", sandboxcode.Folder + "/" + event.File}}, nil)
		if err != nil {
			return err
		}
		event = sandboxcode.Event{}
		if json.Unmarshal(data, &event) != nil {
			run.cut = true
			return nil
		}
		run.bytes += len(data)
		return run.event(ctx, event, false)
	case event.Done != nil:
		run.end = &paasv1.SandboxCodeEnd{Count: event.Done.Count, Milliseconds: event.Done.Milliseconds}
	case event.Error != nil:
		e := event.Error
		return run.send(&codeEvent{Event: &paasv1.StreamSandboxCodeResponse_Error{Error: &paasv1.SandboxCodeError{Name: clean(e.Name, 200), Value: clean(e.Value, 10000), Traceback: clean(e.Traceback, 100000)}}})
	case event.Output != nil:
		run.outputs++
		if run.outputs > mostCodeOutputs || run.bytes > mostCodeBytes {
			run.cut = true
			return nil
		}
		return run.send(&codeEvent{Event: &paasv1.StreamSandboxCodeResponse_Output{Output: codeOutput(event)}})
	}
	return nil
}

func clean(text string, most int) string {
	return strings.ToValidUTF8(text[:min(len(text), most)], "")
}

func codeOutput(event sandboxcode.Event) *paasv1.SandboxCodeOutput {
	out := &paasv1.SandboxCodeOutput{Data: map[string]string{}, Result: event.Output.Result}
	for kind, content := range event.Output.Data {
		out.Data[strings.ToValidUTF8(kind, "")] = strings.ToValidUTF8(content, "\uFFFD")
	}
	if t := event.Output.Table; t != nil {
		out.Table = &paasv1.SandboxTable{Columns: t.Columns, Index: t.Index, TotalRows: t.TotalRows, TotalColumns: t.TotalColumns}
		for _, row := range t.Rows {
			out.Table.Rows = append(out.Table.Rows, string(row))
		}
	}
	return out
}

// wholeCode keeps all the answer together.
func (service SandboxService) wholeCode(ctx context.Context, item db.Sandbox, request *paasv1.RunSandboxCodeRequest) (*paasv1.RunSandboxCodeResponse, error) {
	out := &paasv1.RunSandboxCodeResponse{}
	var stdout, stderr []byte
	add := func(to *[]byte, data []byte) { *to = append(*to, data[:min(len(data), max(1<<20-len(*to), 0))]...) }
	err := service.code(ctx, item, request, func(event *codeEvent) error {
		switch it := event.GetEvent().(type) {
		case *paasv1.StreamSandboxCodeResponse_Stdout:
			add(&stdout, it.Stdout)
		case *paasv1.StreamSandboxCodeResponse_Stderr:
			add(&stderr, it.Stderr)
		case *paasv1.StreamSandboxCodeResponse_Output:
			out.Outputs = append(out.Outputs, it.Output)
		case *paasv1.StreamSandboxCodeResponse_Error:
			out.Error = it.Error
		case *paasv1.StreamSandboxCodeResponse_End:
			out.End = it.End
		}
		return nil
	})
	out.Stdout, out.Stderr = sandboxText(stdout), sandboxText(stderr)
	return out, err
}

func (service SandboxService) codeSandbox(ctx context.Context, id string) (db.Sandbox, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return db.Sandbox{}, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, id)
	if err != nil {
		return item, sandboxError("run code", err)
	}
	return item, nil
}

func (service SandboxService) RunSandboxCode(ctx context.Context, request *paasv1.RunSandboxCodeRequest) (*paasv1.RunSandboxCodeResponse, error) {
	item, err := service.codeSandbox(ctx, request.GetId())
	if err != nil {
		return nil, err
	}
	out, err := service.wholeCode(ctx, item, request)
	if err != nil {
		return nil, sandboxError("run code", err)
	}
	return out, nil
}

func (service SandboxService) StreamSandboxCode(ctx context.Context, request *paasv1.StreamSandboxCodeRequest, out paasv1connect.SandboxServiceStreamSandboxCodeServerStream) error {
	item, err := service.codeSandbox(ctx, request.GetId())
	if err != nil {
		return err
	}
	same := &paasv1.RunSandboxCodeRequest{
		Id: request.GetId(), Code: request.GetCode(), Language: request.GetLanguage(), Context: request.GetContext(), TimeoutSeconds: request.GetTimeoutSeconds(), Restart: request.GetRestart(),
	}
	if err := service.code(ctx, item, same, out.Send); err != nil {
		return sandboxError("run code", err)
	}
	return nil
}
