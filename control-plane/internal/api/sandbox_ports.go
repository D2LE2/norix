package api

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The ports of a sandbox have an address of their own (#408): <port>-<id>.<NORIX_SANDBOX_DOMAIN>. It has to be
// another domain than the one of the panel: what answers there is code that nobody trusts.
const (
	sandboxPublic  = "public"
	sandboxToken   = "token"
	sandboxPrivate = "private"

	sandboxTokenName = "norix_token"   // In the address, once, and then in a cookie.
	sandboxTokenHead = "X-Norix-Token" // For programs.
	maxSandboxPorts  = 16
)

var sandboxPortHost = regexp.MustCompile(`^([1-9][0-9]{0,4})-([0-9a-f]{32})$`)

// sandboxPortBase is the scheme and the domain, or nothing when the server has none.
func sandboxPortBase() (scheme, domain string) {
	text := strings.Trim(strings.ToLower(strings.TrimSpace(os.Getenv("NORIX_SANDBOX_DOMAIN"))), ".")
	if rest, ok := strings.CutPrefix(text, "http://"); ok {
		return "http", rest // Only to test.
	}
	return "https", strings.TrimPrefix(text, "https://")
}

func sandboxPortURL(item db.Sandbox, port int32) string {
	scheme, domain := sandboxPortBase()
	for _, it := range item.Ports {
		if it.Port == port && it.Domain != "" {
			return scheme + "://" + it.Domain
		}
	}
	if domain == "" {
		return ""
	}
	return scheme + "://" + strconv.Itoa(int(port)) + "-" + strings.ReplaceAll(item.ID, "-", "") + "." + domain
}

func (service SandboxService) ExposeSandboxPort(ctx context.Context, request *paasv1.ExposeSandboxPortRequest) (*paasv1.ExposeSandboxPortResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	port := db.SandboxPort{Port: request.GetPort(), Access: request.GetAccess(), Domain: db.NormalizeHostname(request.GetDomain())}
	if port.Access == "" {
		port.Access = sandboxToken
	}
	plain := ""
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err == nil {
		err = checkSandboxPort(port)
	}
	if err == nil {
		// To know that the node can reach it. Nothing has to answer there yet.
		err = db.CheckSandboxNetwork(ctx, service.pool, identity.OrganizationID, db.Sandbox{NodeID: item.NodeID, NodeName: item.NodeName, EgressMode: "open"})
	}
	if err == nil {
		if port.Access == sandboxToken {
			token, hash, tokenErr := auth.NewSessionToken()
			if tokenErr != nil {
				return nil, internalError("make a token", tokenErr)
			}
			plain, port.TokenHash = token, hex.EncodeToString(hash)
		}
		item, err = db.ChangeSandboxPorts(ctx, service.pool, identity.OrganizationID, item.ID, func(ports []db.SandboxPort) ([]db.SandboxPort, error) {
			ports = withoutPort(ports, port.Port)
			if len(ports) >= maxSandboxPorts {
				return nil, db.SandboxProblemf(db.SandboxInvalid, "a sandbox can have %d open ports", maxSandboxPorts)
			}
			return append(ports, port), nil
		})
	}
	if err != nil {
		return nil, sandboxError("open a port", err)
	}
	service.audit(ctx, identity, "port_opened", item, map[string]string{"port": strconv.Itoa(int(port.Port)), "access": port.Access, "domain": port.Domain})
	out := &paasv1.SandboxPort{Port: port.Port, Access: port.Access, Domain: port.Domain, Url: sandboxPortURL(item, port.Port), Token: plain}
	if err := service.withProofs(ctx, identity.OrganizationID, item, []*paasv1.SandboxPort{out}); err != nil {
		return nil, err
	}
	if out.ProofName != "" {
		out.Token = "" // It gets one when it opens: see CheckSandboxPort.
	}
	return &paasv1.ExposeSandboxPortResponse{Port: out}, nil
}

func withoutPort(ports []db.SandboxPort, port int32) []db.SandboxPort {
	return slices.DeleteFunc(ports, func(old db.SandboxPort) bool { return old.Port == port })
}

func checkSandboxPort(port db.SandboxPort) error {
	_, domain := sandboxPortBase()
	if port.Domain != "" {
		if domain != "" && strings.HasSuffix(port.Domain, "."+domain) {
			return db.SandboxProblemf(db.SandboxInvalid, "the names below %s are of Norix: use another one", domain)
		}
		if err := db.CheckSandboxDomain(port.Domain, domain); err != nil {
			return err
		}
	} else if domain == "" {
		return db.SandboxProblemf(db.SandboxUnsupported, "the ports of the sandboxes need a domain: give one of yours, or set NORIX_SANDBOX_DOMAIN in the panel")
	}
	if port.Port < 1 || port.Port > 65535 {
		return db.SandboxProblemf(db.SandboxInvalid, "port must be between 1 and 65535")
	}
	if !slices.Contains([]string{sandboxPublic, sandboxToken, sandboxPrivate}, port.Access) {
		return db.SandboxProblemf(db.SandboxInvalid, "access must be public, token or private")
	}
	return nil
}

func (service SandboxService) CloseSandboxPort(ctx context.Context, request *paasv1.CloseSandboxPortRequest) (*paasv1.CloseSandboxPortResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := db.ChangeSandboxPorts(ctx, service.pool, identity.OrganizationID, request.GetId(), func(ports []db.SandboxPort) ([]db.SandboxPort, error) {
		return withoutPort(ports, request.GetPort()), nil
	})
	if err != nil {
		return nil, sandboxError("close a port", err)
	}
	service.audit(ctx, identity, "port_closed", item, map[string]string{"port": strconv.Itoa(int(request.GetPort()))})
	return &paasv1.CloseSandboxPortResponse{}, nil
}

// sandboxEdge is what the proxy of Norix adds to a visit for a name that is not of an app nor of the panel. It has
// an answer only when it is of a sandbox: the panel is only in its own address.
const sandboxEdge = "X-Norix-Edge"

// SandboxAskPath tells the proxy if a name can have a certificate (#437).
const SandboxAskPath = "/api/sandbox-domains/ask"

// sandboxOfHost finds which sandbox and port an address is of.
func sandboxOfHost(ctx context.Context, systemPool *pgxpool.Pool, host string) (id string, number int32, ours bool, err error) {
	_, domain := sandboxPortBase()
	host = strings.ToLower(host)
	if name, _, err := net.SplitHostPort(host); err == nil && !strings.Contains(domain, ":") { // It has one to test.
		host = name
	}
	if domain != "" {
		if name, below := strings.CutSuffix(host, "."+domain); below {
			match := sandboxPortHost.FindStringSubmatch(name)
			if match == nil {
				return "", 0, true, db.ErrSandboxNotFound
			}
			port, _ := strconv.Atoi(match[1])
			return match[2], int32(port), true, nil
		}
	}
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if net.ParseIP(host) != nil || db.CheckSandboxDomain(host) != nil {
		return "", 0, false, nil
	}
	id, number, err = db.SandboxOfDomain(ctx, systemPool, host)
	if errors.Is(err, db.ErrSandboxNotFound) {
		return "", 0, false, nil
	}
	// Without the database, the panel says it in its own way.
	return id, number, err == nil, err
}

// WithSandboxPorts answers for the addresses of the ports, and gives the rest to the panel. It has to be the
// first one: nothing of the panel can be in those addresses.
func WithSandboxPorts(appPool, systemPool *pgxpool.Pool, panel http.Handler) http.Handler {
	if systemPool == nil {
		return panel
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == SandboxRelayPath { // Of the other panels, whatever name they use for this one.
			panel.ServeHTTP(w, r)
			return
		}
		id, number, ours, err := sandboxOfHost(r.Context(), systemPool, r.Host)
		scheme, _ := sandboxPortBase()
		switch {
		case err != nil && !errors.Is(err, db.ErrSandboxNotFound) && (ours || r.Header.Get(sandboxEdge) != ""):
			http.Error(w, "try again", http.StatusServiceUnavailable)
		case err != nil && ours:
			http.Error(w, "there is nothing here", http.StatusNotFound)
		case ours && r.Header.Get(sandboxEdge) != "" && r.Header.Get("X-Forwarded-Proto") == "http" && scheme == "https":
			http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusPermanentRedirect)
		case ours:
			r.Header.Del(sandboxEdge)
			serveSandboxPort(w, r, appPool, systemPool, id, number)
		case r.Header.Get(sandboxEdge) != "":
			_, _ = w.Write([]byte("norix edge")) // As the proxy says without the panel.
		case r.URL.Path == SandboxAskPath:
			askSandboxDomain(w, r, systemPool)
		default:
			panel.ServeHTTP(w, r)
		}
	})
}

// askSandboxDomain says yes only for a port that is open now, so nobody makes Norix ask for certificates without end.
func askSandboxDomain(w http.ResponseWriter, r *http.Request, systemPool *pgxpool.Pool) {
	id, number, ours, err := sandboxOfHost(r.Context(), systemPool, r.URL.Query().Get("domain"))
	if err == nil && ours {
		var item db.Sandbox
		item, err = db.SandboxForPort(r.Context(), systemPool, id)
		if err == nil && slices.ContainsFunc(item.Ports, func(port db.SandboxPort) bool { return port.Port == number && port.Access != sandboxKitAccess }) {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.Error(w, "no", http.StatusNotFound)
}

func serveSandboxPort(w http.ResponseWriter, r *http.Request, appPool, systemPool *pgxpool.Pool, id string, number int32) {
	item, err := db.SandboxForPort(r.Context(), systemPool, id)
	if err != nil && !errors.Is(err, db.ErrSandboxNotFound) {
		http.Error(w, "try again", http.StatusServiceUnavailable)
		return
	}
	at := slices.IndexFunc(item.Ports, func(port db.SandboxPort) bool { return port.Port == number && port.Access != sandboxKitAccess })
	if err != nil || at < 0 {
		// The same answer for a sandbox that does not exist.
		http.Error(w, "there is nothing here", http.StatusNotFound)
		return
	}
	switch port := item.Ports[at]; port.Access {
	case sandboxPublic:
	case sandboxToken:
		if token := r.URL.Query().Get(sandboxTokenName); token != "" && sameSandboxToken(port, token) {
			scheme, _ := sandboxPortBase()
			http.SetCookie(w, &http.Cookie{Name: sandboxTokenName, Value: token, Path: "/", HttpOnly: true, Secure: scheme == "https", SameSite: http.SameSiteLaxMode, Expires: item.ExpiresAt})
			query := r.URL.Query()
			query.Del(sandboxTokenName) // Out of the address, and of the history.
			http.Redirect(w, r, (&url.URL{Path: "/" + strings.TrimLeft(r.URL.Path, "/"), RawQuery: query.Encode()}).String(), http.StatusFound)
			return
		}
		// All of them: a page of another sandbox can leave one with this name for the whole domain.
		good := func(cookie *http.Cookie) bool { return sameSandboxToken(port, cookie.Value) }
		if !sameSandboxToken(port, r.Header.Get(sandboxTokenHead)) && !slices.ContainsFunc(r.CookiesNamed(sandboxTokenName), good) {
			http.Error(w, "this address needs its token", http.StatusUnauthorized)
			return
		}
	default:
		identity, status, err := shellPerson(r.Context(), systemPool, r.Header.Get(sandboxTokenHead))
		if err != nil || identity.OrganizationID != item.OrganizationID {
			http.Error(w, "this address needs an access token of the panel in "+sandboxTokenHead, max(status, http.StatusUnauthorized))
			return
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go keepSandboxVisit(ctx, cancel, systemPool, id, item.Ports[at], r.Header.Get(sandboxTokenHead))
	r = r.WithContext(ctx)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(out *httputil.ProxyRequest) {
			out.Out.URL.Scheme, out.Out.URL.Host = "http", "sandbox"
			out.Out.Host = r.Host
			out.SetXForwarded()
			hideSandboxToken(out.Out)
		},
		Transport: &http.Transport{
			DisableKeepAlives:  true,
			DisableCompression: true,
			// The program of a sandbox writes them, and by default Go keeps 10 MB of each visit.
			MaxResponseHeaderBytes: 64 << 10,
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return dialSandbox(r.Context(), appPool, item, number)
			},
		},
		FlushInterval: -1,
		ModifyResponse: func(response *http.Response) error {
			keepSandboxCookies(response.Header)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "the sandbox does not answer on this port: "+err.Error(), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

// keepSandboxVisit ends a long visit, such as a WebSocket, when its port is closed or who can enter changes.
func keepSandboxVisit(ctx context.Context, cancel context.CancelFunc, systemPool *pgxpool.Pool, id string, port db.SandboxPort, token string) {
	defer cancel()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		item, err := db.SandboxForPort(ctx, systemPool, id)
		if errors.Is(err, db.ErrSandboxNotFound) || err == nil && !slices.Contains(item.Ports, port) {
			return
		}
		if port.Access == sandboxPrivate {
			if _, status, _ := shellPerson(ctx, systemPool, token); status != 0 && status != http.StatusServiceUnavailable {
				return
			}
		}
	}
}

func sameSandboxToken(port db.SandboxPort, token string) bool {
	hash := hex.EncodeToString(auth.HashSessionToken(token))
	return port.TokenHash != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(port.TokenHash)) == 1
}

// hideSandboxToken takes the tokens out: the code of the sandbox must not see them.
func hideSandboxToken(r *http.Request) {
	r.Header.Del(sandboxTokenHead)
	r.Header.Del(peerHeader)
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, cookie := range cookies {
		if cookie.Name != sandboxTokenName {
			r.AddCookie(cookie)
		}
	}
}

// keepSandboxCookies makes each cookie only of its own address: one for the whole domain would reach the other
// sandboxes.
func keepSandboxCookies(header http.Header) {
	cookies := header.Values("Set-Cookie")
	header.Del("Set-Cookie")
	for _, text := range cookies {
		cookie, err := http.ParseSetCookie(text)
		if err != nil || cookie.Name == sandboxTokenName {
			continue
		}
		cookie.Domain = ""
		header.Add("Set-Cookie", cookie.String())
	}
}

// sandboxConn is a connection with a port of a sandbox, inside the channel of its node.
type sandboxConn struct {
	sandboxStream
	ctx  context.Context
	left []byte
}

func dialSandbox(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, port int32) (net.Conn, error) {
	stream, err := openSandbox(ctx, pool, item, sandboxOperation{Op: "port", Port: port})
	if err != nil {
		return nil, err
	}
	return &sandboxConn{sandboxStream: stream, ctx: ctx}, nil
}

func (c *sandboxConn) Read(into []byte) (int, error) {
	if len(c.left) == 0 {
		chunk, err := c.Next(c.ctx)
		if errors.Is(err, io.EOF) {
			if _, err := c.Outcome(c.ctx); err != nil {
				return 0, err // Nothing listens there.
			}
			return 0, io.EOF
		}
		if err != nil {
			return 0, err
		}
		c.left = chunk.Data
	}
	count := copy(into, c.left)
	c.left = c.left[count:]
	return count, nil
}

func (c *sandboxConn) Write(data []byte) (int, error) {
	if err := c.Send(c.ctx, data); err != nil {
		return 0, err
	}
	return len(data), nil
}

func (c *sandboxConn) Close() error {
	c.sandboxStream.Close()
	return nil
}

type sandboxAddress struct{}

func (sandboxAddress) Network() string { return "sandbox" }
func (sandboxAddress) String() string  { return "sandbox" }

func (c *sandboxConn) LocalAddr() net.Addr  { return sandboxAddress{} }
func (c *sandboxConn) RemoteAddr() net.Addr { return sandboxAddress{} }

// The time of a visit is the one of its request.
func (c *sandboxConn) SetDeadline(time.Time) error      { return nil }
func (c *sandboxConn) SetReadDeadline(time.Time) error  { return nil }
func (c *sandboxConn) SetWriteDeadline(time.Time) error { return nil }
