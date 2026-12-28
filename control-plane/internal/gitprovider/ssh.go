package gitprovider

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

var errSeen = errors.New("seen")

// KnownHost asks a server for its SSH identity, once, when an app starts to use one of its repositories. From
// then on the nodes only accept that one. It returns a line of known_hosts.
func KnownHost(ctx context.Context, address string) (string, error) {
	if !strings.Contains(address, "://") {
		// git@host:owner/name.git
		user, path, _ := strings.Cut(address, ":")
		address = "ssh://" + user + "/" + path
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "ssh" || parsed.Hostname() == "" {
		return "", problem("the server did not give a valid SSH address")
	}
	port := parsed.Port()
	if port == "" {
		port = "22"
	}
	host := net.JoinHostPort(parsed.Hostname(), port)
	silent := problem("%s does not answer with SSH. A private repository needs it", host)
	connection, err := gitssrf.PolicyFromEnv().Dial(ctx, "tcp", host)
	if err != nil {
		return "", silent
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(15 * time.Second))
	var line string
	_, _, _, err = ssh.NewClientConn(connection, host, &ssh.ClientConfig{
		User: "git",
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			line = knownhosts.Line([]string{knownhosts.Normalize(host)}, key)
			return errSeen
		},
	})
	if line == "" {
		return "", silent
	}
	return line, nil
}
