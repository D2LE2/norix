package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The files are read and written with small programs of the shell inside the sandbox (#393): the same ones work
// in a container and in gVisor, and nothing of the node touches its disk. They use only what BusyBox and GNU
// both have. $1 is the path. The code 44 means that it does not exist.
const (
	sandboxMissing = 44
	sandboxNoFile  = " does not exist in the sandbox"
	maxSandboxList = 2000
	maxSandboxPath = 4096

	sandboxStatScript = `[ -e "$1" ] || [ -L "$1" ] || exit 44
stat -c '%f %s %Y' -- "$1" || exit 1
if [ -L "$1" ]; then readlink -- "$1"; fi`

	// A name has no slash, so it ends where the slash is, also with a line break in it.
	sandboxListScript = `[ -e "$1" ] || exit 44
cd -- "$1" || exit 1
set -- .[!.]* ..?* *
for f; do shift; if [ -e "$f" ] || [ -L "$f" ]; then set -- "$@" "$f"; fi; done
[ $# -gt 0 ] || exit 0
printf '%s\0' "$@" | xargs -0 stat -c '%f %s %Y %n/' -- 2>/dev/null
exit 0`

	sandboxMakeDirScript = `mkdir -p -- "$1"`

	sandboxDeleteScript = `[ -e "$1" ] || [ -L "$1" ] || exit 44
if [ "$2" = all ]; then rm -rf -- "$1"; elif [ -d "$1" ] && [ ! -L "$1" ]; then rmdir -- "$1"; else rm -f -- "$1"; fi`

	// Not a device or a pipe: they may never end.
	sandboxReadScript = `[ -e "$1" ] || exit 44
if [ -d "$1" ]; then echo "it is a directory" >&2; exit 1; fi
if [ ! -f "$1" ]; then echo "it is not a normal file" >&2; exit 1; fi
exec cat -- "$1"`

	// Nobody sees half of a file. $2 is the file until it is complete, $3 its permissions, and $4 its size. When
	// the client did not say it, the data ends with the mark $5: without it, something was cut. With $6, it has to be new.
	sandboxWriteScript = `if [ -d "$1" ]; then echo "it is a directory" >&2; exit 1; fi
if [ -n "$6" ] && { [ -e "$1" ] || [ -L "$1" ]; }; then echo "it already exists" >&2; exit 1; fi
mkdir -p -- "${1%/*}/" && cat > "$2" || { rm -f -- "$2"; exit 1; }
if [ -n "$4" ] && [ "$(stat -c %s -- "$2")" != "$4" ]; then rm -f -- "$2"; echo "it did not arrive complete" >&2; exit 1; fi
if [ -z "$4" ]; then
  [ "$(tail -c 32 -- "$2")" = "$5" ] && truncate -s $(($(stat -c %s -- "$2") - 32)) "$2" || { rm -f -- "$2"; echo "it did not arrive complete" >&2; exit 1; }
fi
mode=$3
if [ -z "$mode" ] && [ -f "$1" ]; then mode=$(stat -c %a -- "$1"); fi
if [ -n "$mode" ]; then chmod "$mode" -- "$2"; fi
mv -f -- "$2" "$1" || { rm -f -- "$2"; exit 1; }`
)

func sandboxPath(text string) (string, error) {
	if !strings.HasPrefix(text, "/") || len(text) > maxSandboxPath || strings.ContainsRune(text, 0) {
		return "", db.SandboxProblemf(db.SandboxInvalid, "the path must start with /, such as /root/file.txt")
	}
	return path.Clean(text), nil
}

func sandboxScript(script string, args ...string) sandboxOperation {
	return sandboxOperation{Op: "exec", Command: append([]string{"/bin/sh", "-c", script, "sh"}, args...)}
}

// sandboxScriptError explains why one of the programs above failed.
func sandboxScriptError(outcome sandboxOutcome, file string, stderr []byte) error {
	switch outcome.Code {
	case 0:
		return nil
	case sandboxMissing:
		return db.SandboxProblemf(db.SandboxFileError, "%s"+sandboxNoFile, file)
	}
	reason := strings.TrimSpace(strings.ToValidUTF8(string(stderr), ""))
	if reason == "" {
		reason = fmt.Sprintf("the sandbox could not do it (code %d)", outcome.Code)
	}
	return db.SandboxProblemf(db.SandboxFileError, "%s: %s", file, reason)
}

// file runs one of the programs on a path and returns what it prints.
func (service SandboxService) file(ctx context.Context, id, file, script string, args ...string) (string, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return "", err
	}
	stdout, err := func() ([]byte, error) {
		clean, err := sandboxPath(file)
		if err != nil {
			return nil, err
		}
		item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, id)
		if err != nil {
			return nil, err
		}
		operation := sandboxScript(script, append([]string{clean}, args...)...)
		operation.TimeoutSeconds = 60
		stream, err := openSandbox(ctx, service.pool, item, operation)
		if err != nil {
			return nil, err
		}
		defer stream.Close()
		stdout, stderr, err := sandboxOutput(ctx, stream, 1<<20)
		if err != nil {
			return nil, err
		}
		outcome, err := stream.Outcome(ctx)
		if err != nil {
			return nil, err
		}
		return stdout, sandboxScriptError(outcome, clean, stderr)
	}()
	if err != nil {
		return "", sandboxError("files of a sandbox", err)
	}
	return string(stdout), nil
}

const (
	unixType      = 0o170000
	unixDirectory = 0o040000
	unixLink      = 0o120000
)

// parseSandboxFile reads "81a4 120 1766000000": the mode in hexadecimal, the size and the time.
func parseSandboxFile(text string) (*paasv1.SandboxFile, bool) {
	fields := strings.Fields(text)
	if len(fields) != 3 {
		return nil, false
	}
	mode, err := strconv.ParseUint(fields[0], 16, 32)
	size, err2 := strconv.ParseInt(fields[1], 10, 64)
	modified, err3 := strconv.ParseInt(fields[2], 10, 64)
	return &paasv1.SandboxFile{Mode: uint32(mode), Directory: mode&unixType == unixDirectory, SizeBytes: size, ModifiedAt: modified},
		err == nil && err2 == nil && err3 == nil
}

func (service SandboxService) ListSandboxFiles(ctx context.Context, request *paasv1.ListSandboxFilesRequest) (*paasv1.ListSandboxFilesResponse, error) {
	text, err := service.file(ctx, request.GetId(), request.GetPath(), sandboxListScript)
	if err != nil {
		return nil, err
	}
	out := &paasv1.ListSandboxFilesResponse{Cut: len(text) >= 1<<20}
	for entry := range strings.SplitSeq(text, "/\n") {
		// Three numbers and the name, which can have spaces.
		parts := strings.SplitN(entry, " ", 4)
		if len(parts) != 4 {
			continue
		}
		file, ok := parseSandboxFile(strings.Join(parts[:3], " "))
		if !ok {
			continue
		}
		if len(out.Files) == maxSandboxList {
			out.Cut = true
			break
		}
		file.Path = strings.ToValidUTF8(path.Join(path.Clean(request.GetPath()), parts[3]), "\uFFFD")
		out.Files = append(out.Files, file)
	}
	return out, nil
}

func (service SandboxService) StatSandboxFile(ctx context.Context, request *paasv1.StatSandboxFileRequest) (*paasv1.StatSandboxFileResponse, error) {
	text, err := service.file(ctx, request.GetId(), request.GetPath(), sandboxStatScript)
	if err != nil {
		return nil, err
	}
	first, link, _ := strings.Cut(text, "\n")
	file, ok := parseSandboxFile(first)
	if !ok {
		return nil, sandboxError("stat", db.SandboxProblemf(db.SandboxFileError, "the sandbox gave an answer that Norix does not understand"))
	}
	file.Path = path.Clean(request.GetPath())
	file.Link = strings.ToValidUTF8(strings.TrimSuffix(link, "\n"), "\uFFFD")
	return &paasv1.StatSandboxFileResponse{File: file}, nil
}

func (service SandboxService) MakeSandboxDir(ctx context.Context, request *paasv1.MakeSandboxDirRequest) (*paasv1.MakeSandboxDirResponse, error) {
	_, err := service.file(ctx, request.GetId(), request.GetPath(), sandboxMakeDirScript)
	return &paasv1.MakeSandboxDirResponse{}, err
}

func (service SandboxService) DeleteSandboxFile(ctx context.Context, request *paasv1.DeleteSandboxFileRequest) (*paasv1.DeleteSandboxFileResponse, error) {
	how := "one"
	if request.GetRecursive() {
		how = "all"
	}
	_, err := service.file(ctx, request.GetId(), request.GetPath(), sandboxDeleteScript, how)
	return &paasv1.DeleteSandboxFileResponse{}, err
}

// sandboxHTTPError has the shape of the errors of Connect, so a client reads both in the same way.
func sandboxHTTPError(w http.ResponseWriter, err error) {
	var known *connect.Error
	if !errors.As(sandboxError("sandbox", err), &known) {
		known = connect.NewError(connect.CodeInternal, "internal error")
	}
	status := map[connect.Code]int{
		connect.CodeInvalidArgument: http.StatusBadRequest, connect.CodeNotFound: http.StatusNotFound,
		connect.CodeFailedPrecondition: http.StatusConflict, connect.CodeUnavailable: http.StatusServiceUnavailable,
		connect.CodeUnimplemented: http.StatusNotImplemented,
	}[known.Code()]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	var problem *db.SandboxProblem
	details := []map[string]string{}
	if errors.As(err, &problem) { // The reason, as Connect sends it: v1.SandboxError has only one number.
		value := base64.RawStdEncoding.EncodeToString([]byte{8, byte(problem.Reason)})
		details = append(details, map[string]string{"type": "v1.SandboxError", "value": value})
	}
	writeSandboxError(w, status, known.Code().String(), known.Message(), details...)
}

func writeSandboxError(w http.ResponseWriter, status int, code, message string, details ...map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message, "details": details})
}

// sandboxRequest is what the handlers below have in common: who asks, and a sandbox that works.
func sandboxRequest(w http.ResponseWriter, r *http.Request, appPool, systemPool *pgxpool.Pool) (item db.Sandbox, actor db.AuditActor, ok bool) {
	identity, status, err := shellPerson(r.Context(), systemPool, bearerFromRequest(r))
	if err != nil {
		code := map[int]connect.Code{http.StatusUnauthorized: connect.CodeUnauthenticated, http.StatusForbidden: connect.CodePermissionDenied}[status]
		if code == 0 {
			code = connect.CodeUnavailable
		}
		writeSandboxError(w, status, code.String(), err.Error())
		return item, actor, false
	}
	item, err = usableSandbox(r.Context(), appPool, identity.OrganizationID, r.PathValue("sandboxID"))
	if err != nil {
		sandboxHTTPError(w, err)
		return item, actor, false
	}
	return item, db.AuditActor{UserID: identity.UserID, Email: identity.Email}, true
}

// SandboxFileHandler reads and writes a file of a sandbox: GET and PUT /api/sandboxes/{id}/files?path=/a/file.
// With new=1, PUT does not replace a file.
// The bytes go through, whatever their size: only a small window is in the memory of the panel.
func SandboxFileHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		item, _, ok := sandboxRequest(w, r, appPool, systemPool)
		if !ok {
			return
		}
		file, err := sandboxPath(r.URL.Query().Get("path"))
		if err == nil && r.Method == http.MethodPut {
			err = writeSandboxFile(r.Context(), appPool, item, file, r.URL.Query().Get("mode"), r.URL.Query().Get("new"), r.ContentLength, r.Body)
			if err == nil {
				w.WriteHeader(http.StatusNoContent)
			}
		} else if err == nil {
			err = readSandboxFile(w, r, appPool, item, file)
		}
		if err != nil {
			sandboxHTTPError(w, err)
		}
	}
}

// readSandboxFile returns an error only if it has not sent anything.
func readSandboxFile(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, item db.Sandbox, file string) error {
	ctx := r.Context()
	stream, err := openSandbox(ctx, pool, item, sandboxScript(sandboxReadScript, file))
	if err != nil {
		return err
	}
	defer stream.Close()
	var stderr []byte
	started := false
	start := func() {
		if !started {
			started = true
			// Never a page: it is from code that nobody trusts, in the address of the panel.
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
	}
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err == nil && chunk.Channel == sandboxhub.Stderr {
			stderr = append(stderr, chunk.Data[:min(len(chunk.Data), 4096-len(stderr))]...)
			continue
		}
		if err == nil {
			start()
			_, err = w.Write(chunk.Data)
		}
		if err != nil && started {
			panic(http.ErrAbortHandler) // The client has to see that the file is not complete.
		}
		if err != nil {
			return sandboxStreamError(err)
		}
	}
	outcome, err := stream.Outcome(ctx)
	if err == nil {
		err = sandboxScriptError(outcome, file, stderr)
	}
	if err != nil && started {
		panic(http.ErrAbortHandler)
	}
	if err == nil {
		start() // An empty file.
	}
	return err
}

// writeSandboxFile writes a complete file or nothing. The size is -1 when the client did not say it.
func writeSandboxFile(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, file, mode, fresh string, length int64, content io.Reader) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if number, err := strconv.ParseUint(mode, 8, 32); mode != "" && (err != nil || number > 0o777) {
		return db.SandboxProblemf(db.SandboxInvalid, "mode must be like 644")
	}
	if file == "/" {
		return db.SandboxProblemf(db.SandboxInvalid, "the path has no name of a file")
	}
	size, mark := "", rand.Text()+rand.Text()
	mark = mark[:32]
	if length >= 0 {
		size = strconv.FormatInt(length, 10)
	}
	part := fmt.Sprintf("%s.norix-%d", file, time.Now().UnixNano())
	stream, err := openSandbox(ctx, pool, item, sandboxScript(sandboxWriteScript, file, part, mode, size, mark, fresh))
	if err != nil {
		return err
	}
	defer stream.Close()
	sent := make(chan error, 1)
	go func() {
		buffer := make([]byte, 32<<10)
		for {
			count, err := content.Read(buffer)
			if sendErr := stream.Send(ctx, buffer[:count]); sendErr != nil {
				sent <- nil // The program ended, and it says why.
				return
			}
			if errors.Is(err, io.EOF) {
				if size == "" {
					_ = stream.Send(ctx, []byte(mark))
				}
				sent <- stream.End()
				return
			}
			if err != nil {
				cancel() // Without the end of the file, the program must not think that it is complete.
				sent <- err
				return
			}
		}
	}()
	_, stderr, err := sandboxOutput(ctx, stream, 4096)
	var outcome sandboxOutcome
	if err == nil {
		outcome, err = stream.Outcome(ctx)
	}
	if err != nil {
		stream.Close()
		dropSandboxFile(context.WithoutCancel(ctx), pool, item, part)
		return err
	}
	if err := sandboxScriptError(outcome, file, stderr); err != nil {
		return err
	}
	return <-sent
}

// dropSandboxFile removes what is left of a file that did not arrive complete.
func dropSandboxFile(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, part string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// After the program that writes it ended.
	operation := sandboxScript(`sleep 1; rm -f -- "$1"`, part)
	operation.TimeoutSeconds = 10
	stream, err := openSandbox(ctx, pool, item, operation)
	if err != nil {
		return
	}
	defer stream.Close()
	_, _ = stream.Outcome(ctx)
}

// sandboxTerminalStart opens a terminal, and afterwards says its new size. The person sends it as text; the keys
// and the output are binary.
type sandboxTerminalStart struct {
	Columns uint16   `json:"columns"`
	Rows    uint16   `json:"rows"`
	Command []string `json:"command"`
	// Session is a name for the terminal: its program stays when the connection is cut, and the same name
	// finds it again. Seen says how much of its output the person has.
	Session string  `json:"session"`
	Seen    *uint64 `json:"seen"`
}

var sandboxSession = regexp.MustCompile(`^[A-Za-z0-9._-]{0,64}$`)

// The best shell of the image.
const sandboxShell = `cd 2>/dev/null; if command -v bash >/dev/null; then exec bash -i; fi; exec sh -i`

// SandboxTerminalHandler is a terminal in a sandbox (#392): GET /api/sandboxes/{id}/terminal, a WebSocket.
func SandboxTerminalHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerFromRequest(r)
		item, actor, ok := sandboxRequest(w, r, appPool, systemPool)
		if !ok {
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: originPatterns(), Subprotocols: []string{"norix-terminal"}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(shellMaxFrame)
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go keepShell(ctx, cancel, conn, func() bool {
			_, status, _ := shellPerson(ctx, systemPool, token)
			return status == 0 || status == http.StatusServiceUnavailable
		})
		outcome, err := sandboxTerminal(ctx, cancel, conn, appPool, item, func() {
			if err := db.RecordAudit(ctx, appPool, item.OrganizationID, "sandbox.terminal", "sandbox", item.ID, actor, map[string]string{"name": item.Name}); err != nil {
				slog.Error("audit of a terminal", "error", err)
			}
		})
		end := map[string]any{"exit": outcome.Code}
		if err != nil {
			end = map[string]any{"error": err.Error()}
			var problem *db.SandboxProblem
			if errors.As(err, &problem) {
				end["code"] = sandboxCodes[problem.Reason].String()
			}
		}
		text, _ := json.Marshal(end)
		_ = writeShell(ctx, conn, text)
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}
}

// sandboxKeys reads what the person sends from the start, also while there is no program yet: without a reader,
// the connection looks dead. What is typed before the program is lost.
type sandboxKeys struct {
	mu     sync.Mutex
	size   sandboxTerminalStart
	stream *sandboxStream
}

func (k *sandboxKeys) open(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, operation sandboxOperation) (sandboxStream, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	operation.Terminal, operation.Columns, operation.Rows = true, k.size.Columns, k.size.Rows
	stream, err := openSandbox(ctx, pool, item, operation)
	if err == nil {
		k.stream = &stream
	}
	return stream, err
}

func (k *sandboxKeys) read(ctx context.Context, conn *websocket.Conn) {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		k.mu.Lock()
		stream := k.stream
		if kind == websocket.MessageText {
			if json.Unmarshal(data, &k.size) == nil && stream != nil {
				err = stream.Tell(sandboxOperation{Columns: k.size.Columns, Rows: k.size.Rows})
			}
		}
		k.mu.Unlock()
		if kind == websocket.MessageBinary && stream != nil {
			err = stream.Send(ctx, data)
		}
		if err != nil {
			return
		}
	}
}

func sandboxTerminal(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, pool *pgxpool.Pool, item db.Sandbox, opened func()) (outcome sandboxOutcome, err error) {
	var start sandboxTerminalStart
	first, stop := context.WithTimeout(ctx, 10*time.Second)
	_, text, err := conn.Read(first)
	stop()
	if err != nil || json.Unmarshal(text, &start) != nil {
		return outcome, db.SandboxProblemf(db.SandboxInvalid, `the first message must be the size: {"columns":80,"rows":24}`)
	}
	if !sandboxSession.MatchString(start.Session) {
		return outcome, db.SandboxProblemf(db.SandboxInvalid, "the name of a terminal has at most 64 letters, numbers, dots, - and _")
	}
	keys := &sandboxKeys{size: start}
	go func() {
		defer cancel()
		keys.read(ctx, conn)
	}()
	operation := sandboxScript(sandboxShell)
	if len(start.Command) > 0 {
		operation.Command = start.Command
	} else if id, ok := strings.CutPrefix(item.Template, db.SandboxAgentPrefix); ok {
		if operation, item, err = openSandboxAgent(ctx, conn, pool, item, id); err != nil {
			return outcome, err
		}
	}
	operation.Session, operation.Seen = start.Session, start.Seen
	stream, err := keys.open(ctx, pool, item, operation)
	if err != nil {
		return outcome, err
	}
	defer stream.Close()
	opened()
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			return stream.Outcome(ctx)
		}
		if err != nil {
			return outcome, sandboxStreamError(err)
		}
		kind := websocket.MessageBinary
		if chunk.Channel == sandboxhub.Note {
			kind = websocket.MessageText
		}
		write, done := context.WithTimeout(ctx, shellPing)
		err = conn.Write(write, kind, chunk.Data)
		done()
		if err != nil {
			return outcome, err
		}
	}
}
