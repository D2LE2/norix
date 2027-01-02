package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxkits"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What a sandbox has ready inside (#439, #440, #493): its programs start with it, a person or an assistant sees its
// screen and uses it, and other programs reach its service with a token.

const (
	// sandboxKitAccess is the one of the port of a service. It only answers in /kit, and not in an address of its own.
	sandboxKitAccess = "kit"

	kitStart     = 90 * time.Second
	mostScreen   = 20 << 20
	mostInputs   = 50
	mostTyped    = 10000
	noScreenCode = 97
)

func (service SandboxService) ListSandboxKits(ctx context.Context, _ *paasv1.ListSandboxKitsRequest) (*paasv1.ListSandboxKitsResponse, error) {
	if _, err := service.reader(ctx); err != nil {
		return nil, err
	}
	all, err := sandboxkits.All()
	if err != nil {
		// It is of a file that the administrator of the server wrote.
		return nil, failedPrecondition(err.Error())
	}
	out := &paasv1.ListSandboxKitsResponse{}
	for _, kit := range all {
		out.Kits = append(out.Kits, &paasv1.SandboxKit{
			Id: kit.ID, Kind: kit.Kind, Name: kit.Name, Version: kit.Version, License: kit.License, Website: kit.Website, About: kit.About,
			MemoryMb: kit.MemoryMB, InstallAllow: kit.InstallAllow, Screen: kit.HasScreen(), Service: kit.Port > 0,
		})
	}
	return out, nil
}

// withKit completes the request for the template of a kit.
func withKit(request *paasv1.BuildSandboxTemplateRequest) error {
	kit, err := sandboxkits.ByID(request.GetKit())
	switch {
	case err != nil:
		return db.SandboxProblemf(db.SandboxInvalid, "%v", err)
	case request.GetBase() != "" || request.GetStartCommand() != "" || request.GetReadyCommand() != "":
		return db.SandboxProblemf(db.SandboxInvalid, "a kit has its own base and starts its own programs: to add more, use steps")
	}
	if request.GetName() == "" {
		request.Name = kit.ID
	}
	if request.GetMemoryMb() == 0 {
		request.MemoryMb = kit.MemoryMB
	}
	if request.GetEgressMode() == "" && len(request.GetSteps()) == 0 { // With more steps, nobody knows what they need.
		request.EgressAllow = append(request.EgressAllow, kit.InstallAllow...)
	}
	request.Base, request.Steps = db.SandboxImagePrefix+kit.Image, append(slices.Clone(kit.Steps), request.GetSteps()...)
	if request.Env == nil {
		request.Env = map[string]string{}
	}
	for name, value := range kit.Env() {
		request.Env[name] = value
	}
	return nil
}

// kitOf is what a sandbox has ready. A variable says it, so a person could write any name: it only changes what runs
// inside their own sandbox.
func kitOf(item db.Sandbox) (sandboxkits.Kit, error) {
	id := item.Env[sandboxkits.Variable]
	if id == "" {
		return sandboxkits.Kit{}, db.SandboxProblemf(db.SandboxUnsupported, "the sandbox %s has no browser, desktop or server of tools: create it from a template with one. See: norix sandbox kit ls", item.Name)
	}
	kit, err := sandboxkits.ByID(id)
	if err != nil {
		return kit, db.SandboxProblemf(db.SandboxUnsupported, "this panel does not know what the sandbox %s has: %v", item.Name, err)
	}
	return kit, nil
}

// startKit returns when its programs work. They can be there already: after a pause, or from before.
func (service SandboxService) startKit(ctx context.Context, item db.Sandbox, kit sandboxkits.Kit) error {
	ready := func() (bool, error) {
		_, outcome, err := service.small(ctx, item, sandboxScript(kit.Ready), nil)
		return err == nil && outcome.Code == 0, err
	}
	if good, err := ready(); err != nil || good {
		return err
	}
	random := make([]byte, 16)
	_, _ = rand.Read(random)
	// The lock: two requests at the same time start it once.
	operation := sandboxScript("exec 9>/tmp/.norix-kit && flock -n 9 || exit 0\n" + kit.Start)
	operation.Session, operation.Background = hex.EncodeToString(random), true
	stream, err := openSandbox(ctx, service.pool, item, operation)
	if err != nil {
		return err
	}
	_, err = stream.Next(ctx)
	stream.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return sandboxStreamError(err)
	}
	for end := time.Now().Add(kitStart); ; {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
		if good, err := ready(); err != nil || good {
			return err
		}
		if time.Now().After(end) {
			return db.SandboxProblemf(db.SandboxStart, "the %s did not start in %d seconds. Does the sandbox have enough memory? It needs %d MB", kit.Name, int(kitStart.Seconds()), kit.MemoryMB)
		}
	}
}

// withKitStarted is for a sandbox that somebody just made or started.
func (service SandboxService) withKitStarted(ctx context.Context, item db.Sandbox) error {
	if item.NodeID == "" || item.Env[sandboxkits.Variable] == "" {
		return nil
	}
	kit, err := kitOf(item)
	if err != nil {
		return err
	}
	return service.startKit(ctx, item, kit)
}

func (service SandboxService) OpenSandboxKit(ctx context.Context, request *paasv1.OpenSandboxKitRequest) (*paasv1.OpenSandboxKitResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	var kit sandboxkits.Kit
	if err == nil {
		kit, err = kitOf(item)
	}
	if err == nil && kit.Port == 0 {
		err = db.SandboxProblemf(db.SandboxUnsupported, "the %s has no service for other programs: see its screen", kit.Name)
	}
	if err == nil {
		err = service.startKit(ctx, item, kit)
	}
	if err != nil {
		return nil, sandboxError("open the service of a sandbox", err)
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return nil, internalError("make a token", err)
	}
	item, err = db.ChangeSandboxPorts(ctx, service.pool, identity.OrganizationID, item.ID, func(ports []db.SandboxPort) ([]db.SandboxPort, error) {
		if slices.ContainsFunc(ports, func(port db.SandboxPort) bool { return port.Port == kit.Port && port.Access != sandboxKitAccess }) {
			return nil, db.SandboxProblemf(db.SandboxInvalid, "the port %d has an address: close it first", kit.Port)
		}
		return append(withoutPort(ports, kit.Port), db.SandboxPort{Port: kit.Port, Access: sandboxKitAccess, TokenHash: hex.EncodeToString(hash)}), nil
	})
	if err != nil {
		return nil, sandboxError("open the service of a sandbox", err)
	}
	service.audit(ctx, identity, "kit_opened", item, map[string]string{"kit": kit.ID})
	path := "/kit/" + item.ID
	if kit.Kind == sandboxkits.MCP {
		path += "/mcp"
	}
	return &paasv1.OpenSandboxKitResponse{Path: path, Token: token}, nil
}

func (service SandboxService) CloseSandboxKit(ctx context.Context, request *paasv1.CloseSandboxKitRequest) (*paasv1.CloseSandboxKitResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := db.ChangeSandboxPorts(ctx, service.pool, identity.OrganizationID, request.GetId(), func(ports []db.SandboxPort) ([]db.SandboxPort, error) {
		return slices.DeleteFunc(ports, func(port db.SandboxPort) bool { return port.Access == sandboxKitAccess }), nil
	})
	if err != nil {
		return nil, sandboxError("close the service of a sandbox", err)
	}
	service.audit(ctx, identity, "kit_closed", item, nil)
	return &paasv1.CloseSandboxKitResponse{}, nil
}

// kitHeaders are the only ones that go inside: no cookie and no key of this panel.
var kitHeaders = []string{"Accept", "Content-Type", "Content-Length", "User-Agent", "Mcp-Session-Id", "Mcp-Protocol-Version", "Mcp-Method", "Mcp-Name", "Last-Event-Id",
	"Connection", "Upgrade", "Sec-Websocket-Key", "Sec-Websocket-Version", "Sec-Websocket-Extensions", "Sec-Websocket-Protocol"}

// SandboxKitHandler is /kit/{sandboxID}/…: the service of a kit, in the address of the panel. What answers is code that
// nobody trusts, so it is only for programs: it needs its token in a header, a page of a browser cannot ask, and no
// answer is a page.
func SandboxKitHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, path := strings.ToLower(r.PathValue("sandboxID")), "/"+r.PathValue("path")
		stranger := func() {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeSandboxError(w, http.StatusUnauthorized, "unauthenticated", "this address needs its token: Authorization: Bearer")
		}
		if r.Header.Get("Origin") != "" {
			writeSandboxError(w, http.StatusForbidden, "permission_denied", "this address is for programs, and not for a page")
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || !hookID.MatchString(id) {
			stranger()
			return
		}
		item, err := db.SandboxForPort(r.Context(), systemPool, id)
		if err != nil && !errors.Is(err, db.ErrSandboxNotFound) {
			writeSandboxError(w, http.StatusServiceUnavailable, "unavailable", "try again")
			return
		}
		at := slices.IndexFunc(item.Ports, func(port db.SandboxPort) bool {
			return port.Access == sandboxKitAccess && sameSandboxToken(port, token)
		})
		if err != nil || at < 0 {
			stranger()
			return
		}
		kit, err := kitOf(item)
		if err != nil {
			sandboxHTTPError(w, err)
			return
		}
		path, good := kitPath(kit, r.Method, path)
		if !good {
			writeSandboxError(w, http.StatusNotFound, "not_found", "there is nothing here")
			return
		}
		service := NewSandboxService(appPool)
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go keepSandboxVisit(ctx, cancel, systemPool, id, item.Ports[at], "")
		serveKit(w, r.WithContext(ctx), kit, path, id, func() (net.Conn, error) {
			conn, err := dialSandbox(ctx, appPool, item, kit.Port)
			if err == nil {
				return conn, nil
			}
			return nil, err
		}, func() error { return service.startKit(ctx, item, kit) })
	}
}

// kitPath is the one of the service, and only what it is for.
func kitPath(kit sandboxkits.Kit, method, path string) (string, bool) {
	path = strings.TrimRight(path, "/")
	if kit.Kind == sandboxkits.MCP {
		return path, path == "/mcp" && slices.Contains([]string{http.MethodGet, http.MethodPost, http.MethodDelete}, method)
	}
	return path, method == http.MethodGet && (path == "/json/version" || path == "/json/list" || path == "/json" || strings.HasPrefix(path, "/devtools/"))
}

func serveKit(w http.ResponseWriter, r *http.Request, kit sandboxkits.Kit, path, id string, dial func() (net.Conn, error), start func() error) {
	// It can have stopped with its sandbox.
	if r.Header.Get("Mcp-Session-Id") == "" {
		if err := start(); err != nil {
			sandboxHTTPError(w, err)
			return
		}
	}
	local := "localhost:" + strconv.Itoa(int(kit.Port))
	proxy := &httputil.ReverseProxy{
		Rewrite: func(out *httputil.ProxyRequest) {
			out.Out.URL.Scheme, out.Out.URL.Host, out.Out.URL.Path, out.Out.URL.RawPath = "http", "sandbox", path, ""
			out.Out.Host = local // A browser refuses any other name.
			header := http.Header{}
			for _, name := range kitHeaders {
				if values := out.Out.Header.Values(name); len(values) > 0 {
					header[http.CanonicalHeaderKey(name)] = values
				}
			}
			out.Out.Header = header
		},
		Transport: &http.Transport{
			DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10,
			DialContext: func(context.Context, string, string) (net.Conn, error) { return dial() },
		},
		FlushInterval: -1,
		ModifyResponse: func(response *http.Response) error {
			return cleanKitAnswer(response, func(body []byte) []byte {
				scheme := "ws"
				if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
					scheme = "wss"
				}
				return bytes.ReplaceAll(body, []byte("ws://"+local+"/"), []byte(scheme+"://"+r.Host+"/kit/"+id+"/"))
			}, strings.HasPrefix(path, "/json"))
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeSandboxError(w, http.StatusBadGateway, "unavailable", "the "+kit.Name+" of the sandbox does not answer: "+err.Error())
		},
	}
	proxy.ServeHTTP(w, r)
}

// cleanKitAnswer leaves only data: a page or a cookie from here would be of the panel.
func cleanKitAnswer(response *http.Response, addresses func([]byte) []byte, rewrite bool) error {
	if response.StatusCode == http.StatusSwitchingProtocols {
		response.Header.Del("Set-Cookie")
		return nil
	}
	header := http.Header{}
	for _, name := range []string{"Content-Type", "Content-Length", "Mcp-Session-Id", "Mcp-Protocol-Version", "Allow", "Retry-After"} {
		if value := response.Header.Get(name); value != "" {
			header.Set(name, value)
		}
	}
	if kind, _, _ := mime.ParseMediaType(header.Get("Content-Type")); kind != "application/json" && kind != "text/event-stream" {
		header.Set("Content-Type", "text/plain; charset=utf-8")
	}
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Cache-Control", "no-store")
	response.Header = header
	if rewrite {
		body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
		_ = response.Body.Close()
		if err != nil {
			return err
		}
		body = addresses(body)
		response.Body, response.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		response.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	return nil
}

// hasScreen asks the screen itself: its file stays after a stop.
const hasScreen = "xdotool getdisplaygeometry >/dev/null 2>&1 || exit 97\n"

const screenScript = hasScreen + "maim --format png"

var goodKeys = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}(\+[A-Za-z0-9_]{1,40}){0,4}$`)

// typingDelay is in milliseconds, for each letter. One that the keyboard does not have becomes a new key, and a slow
// program needs time to learn it. A long text has less: it has to end before the command does.
func typingDelay(text string) int {
	for _, letter := range text {
		if letter > 126 {
			return max(8, min(50, 60000/utf8.RuneCountInString(text)))
		}
	}
	return 8
}

// inputScript is a program for the shell. Nothing that a person wrote is in it: the texts are its arguments.
func inputScript(actions []*paasv1.SandboxInput) (script string, args []string, err error) {
	if len(actions) == 0 || len(actions) > mostInputs {
		return "", nil, db.SandboxProblemf(db.SandboxInvalid, "send between 1 and %d actions", mostInputs)
	}
	out := strings.Builder{}
	out.WriteString(hasScreen + "set -e\n")
	for i, action := range actions {
		wrong := func(why string) error {
			return db.SandboxProblemf(db.SandboxInvalid, "the action %d: %s", i+1, why)
		}
		x, y, count := action.GetX(), action.GetY(), max(action.GetCount(), 1)
		for _, at := range []int32{x, y, action.GetToX(), action.GetToY()} {
			if at < 0 || at > 10000 {
				return "", nil, wrong("the place is outside of the screen")
			}
		}
		if count > 100 {
			return "", nil, wrong("count is at most 100")
		}
		argument := func(text string) string {
			args = append(args, text)
			return fmt.Sprintf(`"${%d}"`, len(args))
		}
		move := fmt.Sprintf("xdotool mousemove %d %d", x, y)
		switch action.GetKind() {
		case "move":
			fmt.Fprintln(&out, move)
		case "click":
			button, known := map[string]int{"": 1, "left": 1, "middle": 2, "right": 3}[action.GetButton()]
			if !known || count > 3 {
				return "", nil, wrong("the button is left, middle or right, and count is at most 3")
			}
			fmt.Fprintf(&out, "%s click --repeat %d --delay 60 %d\n", move, count, button)
		case "drag":
			fmt.Fprintf(&out, "%s mousedown 1; sleep 0.1; xdotool mousemove %d %d; sleep 0.1; xdotool mousemove %d %d mouseup 1\n",
				move, (x+action.GetToX())/2, (y+action.GetToY())/2, action.GetToX(), action.GetToY())
		case "scroll":
			button, known := map[string]int{"up": 4, "": 5, "down": 5, "left": 6, "right": 7}[action.GetDirection()]
			if !known {
				return "", nil, wrong("the direction is up, down, left or right")
			}
			fmt.Fprintf(&out, "%s click --repeat %d --delay 30 %d\n", move, count, button)
		case "type":
			if action.GetText() == "" || len(action.GetText()) > mostTyped || strings.ContainsRune(action.GetText(), 0) {
				return "", nil, wrong(fmt.Sprintf("the text is missing, or has more than %d letters", mostTyped))
			}
			fmt.Fprintf(&out, "printf %%s %s | xdotool type --clearmodifiers --delay %d --file -\n", argument(action.GetText()), typingDelay(action.GetText()))
		case "key":
			if !goodKeys.MatchString(action.GetText()) {
				return "", nil, wrong("a key is written like Return, Escape or ctrl+l")
			}
			fmt.Fprintf(&out, "xdotool key --clearmodifiers %s\n", argument(action.GetText()))
		case "wait":
			if action.GetMilliseconds() < 1 || action.GetMilliseconds() > 10000 {
				return "", nil, wrong("it waits between 1 and 10000 milliseconds")
			}
			fmt.Fprintf(&out, "sleep %d.%03d\n", action.GetMilliseconds()/1000, action.GetMilliseconds()%1000)
		default:
			return "", nil, wrong("kind is move, click, drag, scroll, type, key or wait")
		}
	}
	return out.String(), args, nil
}

// onScreen runs something where the windows are, and starts them if they are not there.
func (service SandboxService) onScreen(ctx context.Context, item db.Sandbox, script string, args ...string) ([]byte, error) {
	kit, err := kitOf(item)
	if err != nil {
		return nil, err
	}
	if !kit.HasScreen() {
		return nil, db.SandboxProblemf(db.SandboxUnsupported, "the %s has no screen: open its service for a program", kit.Name)
	}
	for first := true; ; first = false {
		operation := sandboxScript(script, args...)
		operation.TimeoutSeconds, operation.Env = 120, map[string]string{"DISPLAY": sandboxkits.Display}
		stream, err := openSandbox(ctx, service.pool, item, operation)
		if err != nil {
			return nil, err
		}
		_ = stream.End()
		stdout, stderr, err := sandboxOutput(ctx, stream, mostScreen)
		var outcome sandboxOutcome
		if err == nil {
			outcome, err = stream.Outcome(ctx)
		}
		stream.Close()
		switch {
		case err != nil:
			return nil, err
		case outcome.Code == noScreenCode && first:
			if err := service.startKit(ctx, item, kit); err != nil {
				return nil, err
			}
			continue
		case outcome.Code != 0:
			return nil, db.SandboxProblemf(db.SandboxFileError, "the screen does not answer: %s", clean(sandboxText(stderr), 500))
		}
		return stdout, nil
	}
}

func (service SandboxService) screen(ctx context.Context, item db.Sandbox) (*paasv1.GetSandboxScreenResponse, error) {
	png, err := service.onScreen(ctx, item, screenScript)
	if err != nil {
		return nil, err
	}
	// Its size is in the first part of any PNG.
	if len(png) < 24 || len(png) == mostScreen || !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, db.SandboxProblemf(db.SandboxFileError, "the screen did not arrive complete")
	}
	return &paasv1.GetSandboxScreenResponse{Png: png, Width: int32(binary.BigEndian.Uint32(png[16:])), Height: int32(binary.BigEndian.Uint32(png[20:]))}, nil
}

func (service SandboxService) input(ctx context.Context, item db.Sandbox, actions []*paasv1.SandboxInput, screen bool) (*paasv1.GetSandboxScreenResponse, error) {
	script, args, err := inputScript(actions)
	if err != nil {
		return nil, err
	}
	if _, err := service.onScreen(ctx, item, script, args...); err != nil || !screen {
		return nil, err
	}
	select { // What it did has to be drawn.
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(400 * time.Millisecond):
	}
	return service.screen(ctx, item)
}

func (service SandboxService) GetSandboxScreen(ctx context.Context, request *paasv1.GetSandboxScreenRequest) (*paasv1.GetSandboxScreenResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	var out *paasv1.GetSandboxScreenResponse
	if err == nil {
		out, err = service.screen(ctx, item)
	}
	if err != nil {
		return nil, sandboxError("see the screen", err)
	}
	return out, nil
}

func (service SandboxService) SendSandboxInput(ctx context.Context, request *paasv1.SendSandboxInputRequest) (*paasv1.SendSandboxInputResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	var screen *paasv1.GetSandboxScreenResponse
	if err == nil {
		screen, err = service.input(ctx, item, request.GetActions(), request.GetScreen())
	}
	if err != nil {
		return nil, sandboxError("use the screen", err)
	}
	return &paasv1.SendSandboxInputResponse{Screen: screen}, nil
}
