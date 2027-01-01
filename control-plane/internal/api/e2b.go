package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gen/filesystem"
	"github.com/D2LE2/norix/control-plane/internal/gen/filesystem/filesystemconnect"
	"github.com/D2LE2/norix/control-plane/internal/gen/process"
	"github.com/D2LE2/norix/control-plane/internal/gen/process/processconnect"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// E2B (#417): a part of its protocol, so a program that uses its SDK works with Norix. It is only a translation to
// SandboxService. What is not here gets a 501 that says so, never an answer that looks right.
//
//	E2B_API_URL and E2B_SANDBOX_URL = https://<panel>/e2b/<project>, E2B_API_KEY = a token of Norix
const (
	e2bVersion = "0.5.7" // The one of their agent whose requests are the ones below.
	e2bHome    = "/root"
	e2bDocs    = "this part of E2B is not in Norix: see docs/user/e2b-compat.md"

	// The first line is the number of the program, which stays the same after exec.
	e2bStartScript = `echo $$
case "$1" in */bash) [ -x "$1" ] || { shift; set -- /bin/sh "$@"; };; esac
exec "$@"`
	// $1 is /proc/<number>. With the programs that it started, if it has a group of its own.
	// One that ended is not there, also while nobody asked for its code yet. BusyBox takes the "--" that the others need
	// for one program more, and says that it failed.
	e2bSignalScript = `[ -d "$1" ] && ! grep -qs '^State:.*[ZX] (' "$1/status" || exit 44
end=--; kill -s 0 -- $$ 2>/dev/null || end=
kill -s "$2" $end "-${1#/proc/}" 2>/dev/null || kill -s "$2" "${1#/proc/}" 2>/dev/null || exit 44`
	e2bMoveScript = `[ -e "$1" ] || [ -L "$1" ] || exit 44
mv -f -- "$1" "$2"`
)

type e2b struct {
	SandboxService
	systemPool *pgxpool.Pool
}

// e2bAsked is what the address and the headers of a request are about.
type e2bAsked struct{ project, sandbox string }

type e2bAskedKey struct{}

func askedOf(ctx context.Context) e2bAsked {
	asked, _ := ctx.Value(e2bAskedKey{}).(e2bAsked)
	return asked
}

func NewE2BHandler(appPool, systemPool *pgxpool.Pool) http.Handler {
	service := e2b{SandboxService: NewSandboxService(appPool), systemPool: systemPool}
	mux := http.NewServeMux()
	for _, version := range []string{"", "/v2"} {
		mux.HandleFunc("POST "+version+"/sandboxes", service.create)
		mux.HandleFunc("GET "+version+"/sandboxes", service.list)
		mux.HandleFunc("POST "+version+"/sandboxes/{id}/connect", service.connect)
	}
	mux.HandleFunc("GET /sandboxes/{id}", service.get)
	mux.HandleFunc("DELETE /sandboxes/{id}", service.kill)
	mux.HandleFunc("POST /sandboxes/{id}/timeout", service.timeout)
	mux.HandleFunc("POST /sandboxes/{id}/pause", service.pause)
	mux.HandleFunc("GET /health", service.health)
	mux.HandleFunc("GET /files", service.read)
	mux.HandleFunc("POST /files", service.write)
	server := connect.NewServer()
	processconnect.RegisterProcessHandler(server, service)
	filesystemconnect.RegisterFilesystemHandler(server, service)
	connecthttp.Mount(mux, server)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { e2bUnsupported(w, r, e2bDocs) })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := firstNonEmpty(r.Header.Get("X-API-Key"), r.Header.Get("X-Access-Token"), bearerFromRequest(r))
		identity, status, err := shellPerson(r.Context(), systemPool, key)
		if err != nil {
			e2bRefuse(w, status, err.Error())
			return
		}
		user, _, _ := r.BasicAuth()
		if user = firstNonEmpty(user, r.URL.Query().Get("username")); user != "" && user != "root" {
			e2bUnsupported(w, r, "in Norix the programs of a sandbox run as root: do not give another user")
			return
		}
		ctx := contextWithSession(r.Context(), identity)
		asked := e2bAsked{project: r.PathValue("project")}
		// One address has everything of a project, so what is in another one does not exist here.
		id := firstNonEmpty(r.Header.Get("E2b-Sandbox-Id"), e2bPathID(r.PathValue("rest")))
		if len(id) == 32 { // Without its hyphens, as in the address of a port.
			id = id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
		}
		if id != "" {
			item, err := db.GetSandbox(ctx, appPool, identity.OrganizationID, id)
			if err == nil && (item.ProjectID != asked.project || item.State == db.SandboxDeleted || item.State == db.SandboxExpired) {
				err = db.ErrSandboxNotFound
			}
			if errors.Is(err, db.ErrSandboxNotFound) || errors.Is(err, db.ErrInvalidSandbox) {
				status := http.StatusNotFound
				if r.Header.Get("E2b-Sandbox-Id") != "" {
					status = http.StatusBadGateway // What the SDK understands as a sandbox that ended.
				}
				e2bRefuse(w, status, "The sandbox was not found")
				return
			} else if err != nil {
				e2bError(w, err)
				return
			}
			asked.sandbox = item.ID
		}
		inner := r.Clone(context.WithValue(ctx, e2bAskedKey{}, asked))
		inner.URL.Path, inner.URL.RawPath = "/"+r.PathValue("rest"), ""
		mux.ServeHTTP(w, inner)
	})
}

// e2bPathID is the id in sandboxes/<id>/... and v2/sandboxes/<id>/...
func e2bPathID(rest string) string {
	parts := strings.Split(strings.TrimPrefix(rest, "v2/"), "/")
	if len(parts) < 2 || parts[0] != "sandboxes" {
		return ""
	}
	return parts[1]
}

func e2bRefuse(w http.ResponseWriter, status int, message string) {
	e2bAnswer(w, status, map[string]any{"code": status, "message": message})
}

// e2bUnsupported answers a call that has a stream in its own way: its client does not read the body of a 501.
func e2bUnsupported(w http.ResponseWriter, r *http.Request, message string) {
	kind := r.Header.Get("Content-Type")
	if !strings.HasPrefix(kind, "application/connect+") {
		writeSandboxError(w, http.StatusNotImplemented, connect.CodeUnimplemented.String(), message)
		return
	}
	end, _ := json.Marshal(map[string]any{"error": map[string]string{"code": connect.CodeUnimplemented.String(), "message": message}})
	w.Header().Set("Content-Type", kind)
	_, _ = w.Write(append(binary.BigEndian.AppendUint32([]byte{2}, uint32(len(end))), end...))
}

func e2bAnswer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func e2bError(w http.ResponseWriter, err error) {
	known := e2bKnown(err)
	status := map[connect.Code]int{
		connect.CodeNotFound: http.StatusNotFound, connect.CodeInvalidArgument: http.StatusBadRequest,
		// Not 409: for the SDK that means that it is already done.
		connect.CodeFailedPrecondition: http.StatusBadRequest, connect.CodePermissionDenied: http.StatusForbidden,
		connect.CodeUnimplemented: http.StatusNotImplemented, connect.CodeUnavailable: http.StatusServiceUnavailable,
	}[known.Code()]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	e2bRefuse(w, status, known.Message())
}

// e2bKnown gives a file that is not there the code that E2B has for it.
func e2bKnown(err error) *connect.Error {
	var known *connect.Error
	if !errors.As(sandboxError("e2b", err), &known) {
		return connect.NewError(connect.CodeInternal, "internal error")
	}
	if strings.HasSuffix(known.Message(), sandboxNoFile) {
		return connect.NewError(connect.CodeNotFound, known.Message())
	}
	return known
}

// e2bBody reads a JSON object. What it has and Norix does not know is refused, except when it is empty.
func e2bBody(r *http.Request, known map[string]any) error {
	fields := map[string]json.RawMessage{}
	content, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err == nil && len(bytes.TrimSpace(content)) > 0 {
		err = json.Unmarshal(content, &fields)
	}
	if err != nil {
		return db.SandboxProblemf(db.SandboxInvalid, "the request is not JSON")
	}
	for name, value := range fields {
		if slices.Contains([]string{"null", "{}", "[]", "false", `""`}, string(value)) && known[name] == nil {
			continue
		}
		into, ok := known[name]
		if !ok {
			return db.SandboxProblemf(db.SandboxUnsupported, "%s: %s", name, e2bDocs)
		}
		if into != nil && json.Unmarshal(value, into) != nil {
			return db.SandboxProblemf(db.SandboxInvalid, "%s is not valid", name)
		}
	}
	return nil
}

func e2bSandbox(item *paasv1.Sandbox) map[string]any {
	state := "running"
	if item.GetState() != paasv1.SandboxState_SANDBOX_STATE_RUNNING && item.GetState() != paasv1.SandboxState_SANDBOX_STATE_CREATING {
		state = "paused" // Also one that is stopped: connect starts it.
	}
	started := time.Unix(item.GetCreatedAt(), 0).UTC()
	return map[string]any{
		"sandboxID": strings.ReplaceAll(item.GetId(), "-", ""), "templateID": item.GetTemplate(), "clientID": "norix",
		"alias": item.GetName(), "envdVersion": e2bVersion, "state": state, "metadata": map[string]string{},
		"cpuCount": item.GetCpu(), "memoryMB": item.GetMemoryMb(), "diskSizeMB": item.GetDiskMb(),
		"startedAt": started, "endAt": time.Unix(item.GetExpiresAt(), 0).UTC(),
	}
}

// answer adds what a client needs to use the sandbox: the same token that it already has.
func (service e2b) answer(w http.ResponseWriter, r *http.Request, status int, item *paasv1.Sandbox) {
	out := e2bSandbox(item)
	out["envdAccessToken"] = firstNonEmpty(r.Header.Get("X-API-Key"), bearerFromRequest(r))
	if _, domain := sandboxPortBase(); domain != "" {
		out["domain"] = domain // <port>-<id>.<domain> is also how Norix names a port.
	}
	e2bAnswer(w, status, out)
}

func (service e2b) create(w http.ResponseWriter, r *http.Request) {
	asked := &paasv1.CreateSandboxRequest{ProjectId: askedOf(r.Context()).project, TtlSeconds: 300, EgressMode: "open"}
	asked.Name = "e2b-" + strings.ToLower(rand.Text()[:10])
	internet := true
	err := e2bBody(r, map[string]any{
		"templateID": &asked.Template, "timeout": &asked.TtlSeconds, "envVars": &asked.Env,
		"cpuCount": &asked.Cpu, "memoryMB": &asked.MemoryMb, "allow_internet_access": &internet,
		"secure": nil, // It always is.
	})
	if asked.Template == "base" {
		asked.Template = "blank"
	}
	if !internet {
		asked.EgressMode = "restricted"
	}
	var made *paasv1.CreateSandboxResponse
	if err == nil {
		made, err = service.CreateSandbox(r.Context(), asked)
	}
	if err != nil {
		e2bError(w, err)
		return
	}
	service.answer(w, r, http.StatusCreated, made.GetSandbox())
}

func (service e2b) list(w http.ResponseWriter, r *http.Request) {
	for name := range r.URL.Query() {
		if !slices.Contains([]string{"limit", "state"}, name) {
			e2bRefuse(w, http.StatusNotImplemented, name+": "+e2bDocs)
			return
		}
	}
	found, err := service.ListSandboxes(r.Context(), &paasv1.ListSandboxesRequest{ProjectId: askedOf(r.Context()).project})
	if err != nil {
		e2bError(w, err)
		return
	}
	states := strings.Split(strings.Join(r.URL.Query()["state"], ","), ",")
	out := []map[string]any{}
	for _, item := range found.GetSandboxes() { // All in one page.
		if item.GetState() == paasv1.SandboxState_SANDBOX_STATE_FAILED || item.GetState() == paasv1.SandboxState_SANDBOX_STATE_EXPIRED {
			continue
		}
		it := e2bSandbox(item)
		if states[0] == "" || slices.Contains(states, it["state"].(string)) {
			out = append(out, it)
		}
	}
	e2bAnswer(w, http.StatusOK, out)
}

func (service e2b) get(w http.ResponseWriter, r *http.Request) {
	found, err := service.GetSandbox(r.Context(), &paasv1.GetSandboxRequest{Id: askedOf(r.Context()).sandbox})
	if err != nil {
		e2bError(w, err)
		return
	}
	service.answer(w, r, http.StatusOK, found.GetSandbox())
}

func (service e2b) kill(w http.ResponseWriter, r *http.Request) {
	if _, err := service.DestroySandbox(r.Context(), &paasv1.DestroySandboxRequest{Id: askedOf(r.Context()).sandbox}); err != nil {
		e2bError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// still waits for one that is changing.
func (service e2b) still(ctx context.Context, id string) (item *paasv1.Sandbox, err error) {
	for range 120 {
		found, err := service.GetSandbox(ctx, &paasv1.GetSandboxRequest{Id: id})
		if err != nil {
			return nil, err
		}
		switch item = found.GetSandbox(); item.GetState() {
		case paasv1.SandboxState_SANDBOX_STATE_CREATING, paasv1.SandboxState_SANDBOX_STATE_PAUSING, paasv1.SandboxState_SANDBOX_STATE_STOPPING:
		default:
			return item, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return item, nil
}

// connect starts it if it does not run. The time of one that runs can only grow, as in E2B. One that was paused had
// all the time that there is, and now it has what was asked.
func (service e2b) connect(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), askedOf(r.Context()).sandbox
	seconds := int32(300)
	err := e2bBody(r, map[string]any{"timeout": &seconds})
	var item *paasv1.Sandbox
	if err == nil {
		item, err = service.still(ctx, id)
	}
	started := false
	switch item.GetState() {
	case paasv1.SandboxState_SANDBOX_STATE_PAUSED, paasv1.SandboxState_SANDBOX_STATE_STOPPED, paasv1.SandboxState_SANDBOX_STATE_FAILED:
		started = true
		_, err = service.StartSandbox(ctx, &paasv1.StartSandboxRequest{Id: id})
	}
	if err == nil && (started || item.GetExpiresAt() < time.Now().Unix()+int64(seconds)) {
		var more *paasv1.ExtendSandboxResponse
		if more, err = service.ExtendSandbox(ctx, &paasv1.ExtendSandboxRequest{Id: id, TtlSeconds: seconds}); err == nil {
			item = more.GetSandbox()
		}
	}
	if err == nil && item.GetState() != paasv1.SandboxState_SANDBOX_STATE_RUNNING {
		err = db.SandboxProblemf(db.SandboxNotRunning, "the sandbox could not start: %s", item.GetStateMessage())
	}
	if err != nil {
		e2bError(w, err)
		return
	}
	service.answer(w, r, http.StatusOK, item)
}

func (service e2b) timeout(w http.ResponseWriter, r *http.Request) {
	var seconds int32
	err := e2bBody(r, map[string]any{"timeout": &seconds})
	if err == nil {
		_, err = service.ExtendSandbox(r.Context(), &paasv1.ExtendSandboxRequest{Id: askedOf(r.Context()).sandbox, TtlSeconds: seconds})
	}
	if err != nil {
		e2bError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (service e2b) pause(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), askedOf(r.Context()).sandbox
	memory := true
	err := e2bBody(r, map[string]any{"memory": &memory})
	var item *paasv1.Sandbox
	if err == nil {
		item, err = service.still(ctx, id)
	}
	if err == nil && e2bSandbox(item)["state"] == "paused" {
		e2bRefuse(w, http.StatusConflict, "it is already paused")
		return
	}
	if err == nil { // In E2B, one that is paused stays. Here it has the most that there is.
		_, err = service.ExtendSandbox(ctx, &paasv1.ExtendSandboxRequest{Id: id, TtlSeconds: db.MaxSandboxTTLSeconds})
	}
	if err == nil && memory {
		_, err = service.PauseSandbox(ctx, &paasv1.PauseSandboxRequest{Id: id})
	} else if err == nil { // Only its files.
		_, err = service.StopSandbox(ctx, &paasv1.StopSandboxRequest{Id: id})
	}
	if err != nil {
		if left := item.GetExpiresAt() - time.Now().Unix(); left > 0 { // It goes on, with the time that it had.
			_, _ = service.ExtendSandbox(ctx, &paasv1.ExtendSandboxRequest{Id: id, TtlSeconds: int32(left)})
		}
		e2bError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (service e2b) usable(ctx context.Context) (db.Sandbox, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return db.Sandbox{}, err
	}
	if askedOf(ctx).sandbox == "" {
		return db.Sandbox{}, db.SandboxProblemf(db.SandboxInvalid, "the header E2b-Sandbox-Id is missing: use a newer version of the SDK of E2B")
	}
	return usableSandbox(ctx, service.pool, identity.OrganizationID, askedOf(ctx).sandbox)
}

func (service e2b) health(w http.ResponseWriter, r *http.Request) {
	if _, err := service.usable(r.Context()); err != nil {
		e2bRefuse(w, http.StatusBadGateway, "The sandbox was not found: "+e2bKnown(err).Message())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// e2bPath makes a path complete: E2B starts from the folder of the user.
func e2bPath(text string) string {
	if strings.HasPrefix(text, "/") {
		return text
	}
	return path.Join(e2bHome, strings.TrimPrefix(text, "~/"))
}

func (service e2b) read(w http.ResponseWriter, r *http.Request) {
	item, err := service.usable(r.Context())
	var file string
	if err == nil {
		file, err = sandboxPath(e2bPath(r.URL.Query().Get("path")))
	}
	if err == nil {
		err = readSandboxFile(w, r, service.pool, item, file)
	}
	if err != nil {
		e2bError(w, err)
	}
}

// write gets one file as it is, or several as a form.
func (service e2b) write(w http.ResponseWriter, r *http.Request) {
	item, err := service.usable(r.Context())
	out := []map[string]string{}
	save := func(name string, length int64, content io.Reader) error {
		file, err := sandboxPath(e2bPath(name))
		if err == nil {
			err = writeSandboxFile(r.Context(), service.pool, item, file, "", "", length, content)
		}
		out = append(out, map[string]string{"name": path.Base(file), "path": file, "type": "file"})
		return err
	}
	given := r.URL.Query().Get("path")
	form, formErr := r.MultipartReader()
	switch {
	case err != nil:
	case formErr != nil && r.Header.Get("Content-Encoding") == "gzip":
		var content *gzip.Reader
		if content, err = gzip.NewReader(r.Body); err != nil {
			err = db.SandboxProblemf(db.SandboxInvalid, "it is not gzip")
		} else {
			err = save(given, -1, content)
		}
	case formErr != nil:
		err = save(given, r.ContentLength, r.Body)
	default:
		for err == nil {
			part, next := form.NextRawPart()
			if errors.Is(next, io.EOF) {
				break
			}
			if next != nil {
				err = db.SandboxProblemf(db.SandboxInvalid, "the form is not complete")
				break
			}
			// Not part.FileName: it removes the folders.
			_, about, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			err = save(firstNonEmpty(given, about["filename"]), -1, part)
		}
	}
	if err != nil {
		e2bError(w, err)
		return
	}
	e2bAnswer(w, http.StatusOK, out)
}

// Start runs a command until it ends. If the client goes away, it stops: E2B would let it go on.
func (service e2b) Start(ctx context.Context, request *process.StartRequest, out processconnect.ProcessStartServerStream) error {
	asked := request.GetProcess()
	if request.Pty != nil || request.Tag != nil || request.GetStdin() {
		return connect.NewError(connect.CodeUnimplemented, "a terminal, a tag or an open stdin: "+e2bDocs)
	}
	if _, err := service.usable(ctx); err != nil {
		return e2bKnown(err)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var lock sync.Mutex
	send := func(event *process.ProcessEvent) error {
		lock.Lock()
		defer lock.Unlock()
		return out.Send(&process.StartResponse{Event: event})
	}
	started := false
	go func() { // What is between them closes a connection where nothing comes.
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(30 * time.Second):
			}
			lock.Lock()
			if started && ctx.Err() == nil {
				_ = out.Send(&process.StartResponse{Event: &process.ProcessEvent{Event: &process.ProcessEvent_Keepalive{Keepalive: &process.ProcessEvent_KeepAlive{}}}})
			}
			lock.Unlock()
		}
	}()
	command := append([]string{asked.GetCmd()}, asked.GetArgs()...)
	var first, early []byte // What stderr says can come before the first line.
	err := service.streamExec(ctx, &paasv1.StreamExecSandboxRequest{
		Id: askedOf(ctx).sandbox, Env: asked.GetEnvs(), Cwd: e2bPath(asked.GetCwd()),
		Command: append([]string{"/bin/sh", "-c", e2bStartScript, "sh"}, command...),
	}, command, func(event *paasv1.StreamExecSandboxResponse) error {
		stdout, stderr := event.GetStdout(), event.GetStderr()
		if !started {
			first, early = append(first, stdout...), append(early, stderr...)
			line, rest, complete := bytes.Cut(first, []byte("\n"))
			if len(first)+len(early) > 64<<10 && !complete {
				return connect.NewError(connect.CodeInternal, "the command did not start: its shell writes without end")
			}
			if !complete && event.GetExit() == nil {
				return nil
			}
			pid, err := strconv.ParseUint(string(line), 10, 32)
			if err != nil {
				return connect.NewError(connect.CodeInternal, "the command did not start")
			}
			lock.Lock()
			started = true
			lock.Unlock()
			if err := send(&process.ProcessEvent{Event: &process.ProcessEvent_Start{Start: &process.ProcessEvent_StartEvent{Pid: uint32(pid)}}}); err != nil {
				return err
			}
			stdout, stderr = rest, early
		}
		for _, data := range []*process.ProcessEvent_DataEvent{
			{Output: &process.ProcessEvent_DataEvent_Stdout{Stdout: stdout}}, {Output: &process.ProcessEvent_DataEvent_Stderr{Stderr: stderr}},
		} {
			if len(data.GetStdout())+len(data.GetStderr()) == 0 {
				continue
			}
			if err := send(&process.ProcessEvent{Event: &process.ProcessEvent_Data{Data: data}}); err != nil {
				return err
			}
		}
		if exit := event.GetExit(); exit != nil {
			return send(&process.ProcessEvent{Event: &process.ProcessEvent_End{End: &process.ProcessEvent_EndEvent{
				ExitCode: exit.GetCode(), Exited: true, Status: fmt.Sprintf("exit status %d", exit.GetCode()),
			}}})
		}
		return nil
	})
	if err != nil {
		return e2bKnown(err)
	}
	return nil
}

func (service e2b) SendSignal(ctx context.Context, request *process.SendSignalRequest) (*process.SendSignalResponse, error) {
	pid := request.GetProcess().GetPid()
	name := map[process.Signal]string{process.Signal_SIGNAL_SIGKILL: "KILL", process.Signal_SIGNAL_SIGTERM: "TERM"}[request.GetSignal()]
	if pid <= 1 || name == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the program or the signal is missing")
	}
	_, err := service.file(ctx, askedOf(ctx).sandbox, "/proc/"+strconv.Itoa(int(pid)), e2bSignalScript, name)
	if err != nil {
		return nil, e2bKnown(err)
	}
	return &process.SendSignalResponse{}, nil
}

func e2bEntry(file *paasv1.SandboxFile) *filesystem.EntryInfo {
	mode := fs.FileMode(file.GetMode() & 0o777)
	out := &filesystem.EntryInfo{
		Name: path.Base(file.GetPath()), Path: file.GetPath(), Size: file.GetSizeBytes(), Mode: file.GetMode() & 0o7777,
		Type: filesystem.FileType_FILE_TYPE_FILE, ModifiedTime: timestamppb.New(time.Unix(file.GetModifiedAt(), 0)),
	}
	switch file.GetMode() & unixType {
	case unixDirectory:
		mode |= fs.ModeDir
		out.Type = filesystem.FileType_FILE_TYPE_DIRECTORY
	case unixLink:
		mode |= fs.ModeSymlink
		out.Type, out.IsSymlink = filesystem.FileType_FILE_TYPE_SYMLINK, true
		if file.GetLink() != "" {
			out.SymlinkTarget = &file.Link
		}
	}
	out.Permissions = mode.String()
	return out
}

func (service e2b) stat(ctx context.Context, file string) (*filesystem.EntryInfo, error) {
	found, err := service.StatSandboxFile(ctx, &paasv1.StatSandboxFileRequest{Id: askedOf(ctx).sandbox, Path: e2bPath(file)})
	if err != nil {
		return nil, e2bKnown(err)
	}
	return e2bEntry(found.GetFile()), nil
}

func (service e2b) Stat(ctx context.Context, request *filesystem.StatRequest) (*filesystem.StatResponse, error) {
	entry, err := service.stat(ctx, request.GetPath())
	return &filesystem.StatResponse{Entry: entry}, err
}

func (service e2b) MakeDir(ctx context.Context, request *filesystem.MakeDirRequest) (*filesystem.MakeDirResponse, error) {
	if _, err := service.stat(ctx, request.GetPath()); err == nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, "it already exists")
	} else if connect.CodeOf(err) != connect.CodeNotFound {
		return nil, err
	}
	if _, err := service.MakeSandboxDir(ctx, &paasv1.MakeSandboxDirRequest{Id: askedOf(ctx).sandbox, Path: e2bPath(request.GetPath())}); err != nil {
		return nil, e2bKnown(err)
	}
	entry, err := service.stat(ctx, request.GetPath())
	return &filesystem.MakeDirResponse{Entry: entry}, err
}

func (service e2b) Move(ctx context.Context, request *filesystem.MoveRequest) (*filesystem.MoveResponse, error) {
	to, err := sandboxPath(e2bPath(request.GetDestination()))
	if err == nil {
		_, err = service.file(ctx, askedOf(ctx).sandbox, e2bPath(request.GetSource()), e2bMoveScript, to)
	}
	if err != nil {
		return nil, e2bKnown(err)
	}
	entry, err := service.stat(ctx, to)
	return &filesystem.MoveResponse{Entry: entry}, err
}

func (service e2b) ListDir(ctx context.Context, request *filesystem.ListDirRequest) (*filesystem.ListDirResponse, error) {
	out := &filesystem.ListDirResponse{}
	level := []string{e2bPath(request.GetPath())}
	for range max(request.GetDepth(), 1) {
		var next []string
		for _, folder := range level {
			found, err := service.ListSandboxFiles(ctx, &paasv1.ListSandboxFilesRequest{Id: askedOf(ctx).sandbox, Path: folder})
			if err != nil {
				return nil, e2bKnown(err)
			}
			for _, file := range found.GetFiles() {
				out.Entries = append(out.Entries, e2bEntry(file))
				if file.GetDirectory() {
					next = append(next, file.GetPath())
				}
			}
			if found.GetCut() || len(out.Entries) > maxSandboxList {
				return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Sprintf("there are more than %d files: list a smaller folder", maxSandboxList))
			}
		}
		if level = next; len(level) == 0 {
			break
		}
	}
	return out, nil
}

// Remove says nothing about what was not there, as in E2B.
func (service e2b) Remove(ctx context.Context, request *filesystem.RemoveRequest) (*filesystem.RemoveResponse, error) {
	_, err := service.DeleteSandboxFile(ctx, &paasv1.DeleteSandboxFileRequest{Id: askedOf(ctx).sandbox, Path: e2bPath(request.GetPath()), Recursive: true})
	if err != nil {
		if known := e2bKnown(err); known.Code() != connect.CodeNotFound {
			return nil, known
		}
	}
	return &filesystem.RemoveResponse{}, nil
}
