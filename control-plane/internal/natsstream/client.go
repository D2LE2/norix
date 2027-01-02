// Package natsstream reads a stream of NATS JetStream (#495): https://docs.nats.io/reference/reference-protocols/nats-protocol.
// It is small and its own because the server is of a person that the panel does not know. The library of NATS reserves
// the memory that the server says for a message, in a goroutine of its own: one line of a bad server ended the panel.
// Here each size has a limit, and there is no goroutine.
package natsstream

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	mostLine   = 64 << 10
	mostAnswer = 1 << 20  // Of the API of JetStream.
	mostData   = 64 << 20 // The most that NATS lets a message have. What goes over Keep is thrown away.
	answerTime = 15 * time.Second
)

// Options say how to get in, and how much of each message to keep.
type Options struct {
	Key  string // A token, user:password, or the content of a .creds. Empty: none.
	Keep int
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// Message is one of a subject. Reply has where to answer.
type Message struct {
	Subject, Reply, status string
	Data                   []byte
	Cut                    bool // Data is only the beginning.
}

// Conn is for one goroutine.
type Conn struct {
	net    net.Conn
	in     *bufio.Reader
	inbox  string
	count  int
	keep   int
	queued []Message // They came while it waited for another answer.
	stop   func() bool
}

type serverInfo struct {
	Nonce       string `json:"nonce"`
	TLSRequired bool   `json:"tls_required"`
}

// Connect ends with ctx: what waits returns then.
func Connect(ctx context.Context, address string, options Options) (*Conn, error) {
	target, err := url.Parse(address)
	if err != nil {
		return nil, errors.New("the address is not valid")
	}
	port := target.Port()
	if port == "" {
		port = "4222"
	}
	raw, err := options.Dial(ctx, "tcp", net.JoinHostPort(target.Hostname(), port))
	if err != nil {
		// Without the reason: it would say what there is in the network of the panel.
		return nil, errors.New("nothing answers in that address, or it is not allowed")
	}
	c := &Conn{net: raw, in: bufio.NewReaderSize(raw, mostLine), keep: options.Keep, inbox: "_INBOX." + rand.Text()}
	c.stop = context.AfterFunc(ctx, func() { _ = raw.Close() })
	if err := c.greet(ctx, target, options.Key); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Conn) Close() {
	c.stop()
	_ = c.net.Close()
}

func (c *Conn) greet(ctx context.Context, target *url.URL, key string) error {
	_ = c.net.SetDeadline(time.Now().Add(answerTime))
	line, err := c.line()
	if err != nil {
		return err
	}
	var info serverInfo
	text, ok := strings.CutPrefix(line, "INFO ")
	if !ok || json.Unmarshal([]byte(text), &info) != nil {
		return errors.New("what answers is not NATS")
	}
	if target.Scheme == "tls" || info.TLSRequired {
		secure := tls.Client(c.net, &tls.Config{ServerName: target.Hostname(), MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("TLS: %w", err)
		}
		c.net, c.in = secure, bufio.NewReaderSize(secure, mostLine)
	}
	hello := map[string]any{"verbose": false, "pedantic": false, "lang": "go", "version": "1", "name": "norix", "protocol": 1, "headers": true, "no_responders": true}
	if err := addKey(hello, key, info.Nonce); err != nil {
		return err
	}
	encoded, err := json.Marshal(hello)
	if err != nil {
		return err
	}
	if err := c.write("CONNECT " + string(encoded) + "\r\nPING\r\n"); err != nil {
		return err
	}
	for {
		line, err := c.line()
		if err != nil {
			return err
		}
		if line == "PONG" {
			break
		}
		if problem, bad := strings.CutPrefix(line, "-ERR"); bad {
			return fmt.Errorf("it does not let Norix in: %s", short(problem))
		}
	}
	return c.write("SUB " + c.inbox + ".* 1\r\n")
}

// addKey fills in who Norix is.
func addKey(hello map[string]any, key, nonce string) error {
	switch user, password, pair := strings.Cut(key, ":"); {
	case key == "":
	case strings.Contains(key, "BEGIN NATS USER JWT"):
		jwt, seed := section(key, "NATS USER JWT"), section(key, "USER NKEY SEED")
		raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(seed)
		// Two bytes say what it is, and the last two are a sum. 18 << 3: the seed of a user begins with S.
		if jwt == "" || err != nil || len(raw) != 2+ed25519.SeedSize+2 || raw[0]&0xf8 != 18<<3 {
			return errors.New("the content of the .creds is not complete")
		}
		signature := ed25519.Sign(ed25519.NewKeyFromSeed(raw[2:2+ed25519.SeedSize]), []byte(nonce))
		hello["jwt"], hello["sig"] = jwt, base64.RawURLEncoding.EncodeToString(signature)
	case pair:
		hello["user"], hello["pass"] = user, password
	default:
		hello["auth_token"] = key
	}
	return nil
}

// section is what is between "-----BEGIN name-----" and the next dashes.
func section(text, name string) string {
	_, rest, _ := strings.Cut(text, "BEGIN "+name)
	rest = strings.TrimLeft(rest, "-")
	inside, _, _ := strings.Cut(rest, "---")
	return strings.TrimSpace(inside)
}

func short(text string) string {
	text = strings.Trim(strings.ToValidUTF8(text, "\uFFFD"), " '\r\n")
	return text[:min(len(text), 200)]
}

func (c *Conn) write(text string) error {
	_ = c.net.SetWriteDeadline(time.Now().Add(answerTime))
	if _, err := io.WriteString(c.net, text); err != nil {
		return errors.New("the connection was cut")
	}
	return nil
}

func (c *Conn) line() (string, error) {
	line, err := c.in.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return "", errors.New("it sends a line that is too long")
	}
	if err != nil {
		var late net.Error
		if errors.As(err, &late) && late.Timeout() {
			return "", errors.New("it did not answer in time")
		}
		return "", errors.New("the connection was cut")
	}
	return strings.TrimRight(string(line), "\r\n"), nil
}

// receive returns the next message, and answers what the server asks meanwhile.
func (c *Conn) receive(until time.Time) (Message, error) {
	for {
		_ = c.net.SetReadDeadline(until)
		line, err := c.line()
		if err != nil {
			return Message{}, err
		}
		kind, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(kind) {
		case "PING":
			if err := c.write("PONG\r\n"); err != nil {
				return Message{}, err
			}
		case "MSG", "HMSG":
			_ = c.net.SetReadDeadline(time.Now().Add(time.Minute)) // The rest of one that began.
			return c.message(kind, strings.Fields(rest))
		case "-ERR":
			return Message{}, fmt.Errorf("NATS says: %s", short(rest))
		}
	}
}

// message reads "subject sid [reply] [size of the headers] size", and what comes after it.
func (c *Conn) message(kind string, parts []string) (m Message, err error) {
	sizes := 1
	if strings.EqualFold(kind, "HMSG") {
		sizes = 2
	}
	wrong := errors.New("it sends something that is not NATS")
	if len(parts) != 2+sizes && len(parts) != 3+sizes {
		return m, wrong
	}
	m.Subject = parts[0]
	if len(parts) == 3+sizes {
		m.Reply = parts[2]
	}
	total, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil || total < 0 || total > mostData {
		return m, wrong
	}
	head := int64(0)
	if sizes == 2 {
		if head, err = strconv.ParseInt(parts[len(parts)-2], 10, 64); err != nil || head < 0 || head > total || head > mostLine {
			return m, wrong
		}
		headers := make([]byte, head)
		if _, err := io.ReadFull(c.in, headers); err != nil {
			return m, errors.New("the connection was cut")
		}
		// "NATS/1.0 404 No Messages"
		first, _, _ := strings.Cut(string(headers), "\r\n")
		m.status = strings.TrimSpace(strings.TrimPrefix(first, "NATS/1.0"))
	}
	limit := int64(c.keep)
	if strings.HasPrefix(m.Subject, c.inbox) {
		limit = mostAnswer
	}
	size := total - head
	if m.Data, err = io.ReadAll(io.LimitReader(c.in, min(size, limit))); err == nil && int64(len(m.Data)) < min(size, limit) {
		err = io.ErrUnexpectedEOF
	}
	if err == nil && size > limit {
		m.Cut = true
		_, err = io.CopyN(io.Discard, c.in, size-limit)
	}
	if err == nil {
		_, err = c.in.Discard(2)
	}
	if err != nil {
		return m, errors.New("the connection was cut")
	}
	return m, nil
}

// Request sends something and waits for its answer.
func (c *Conn) Request(subject string, data []byte) (Message, error) {
	c.count++
	reply := c.inbox + "." + strconv.Itoa(c.count)
	if err := c.publish(subject, reply, data); err != nil {
		return Message{}, err
	}
	for until := time.Now().Add(answerTime); ; {
		got, err := c.receive(until)
		if err != nil {
			return got, err
		}
		if got.Subject != reply {
			if len(c.queued) < 1000 {
				c.queued = append(c.queued, got)
			}
			continue
		}
		if strings.HasPrefix(got.status, "503") {
			return got, errors.New("nobody answers there: does the server have JetStream?")
		}
		return got, nil
	}
}

func (c *Conn) publish(subject, reply string, data []byte) error {
	if strings.ContainsAny(subject+reply, " \t\r\n") || subject == "" {
		return errors.New("the subject is not valid")
	}
	return c.write("PUB " + strings.TrimSpace(subject+" "+reply) + " " + strconv.Itoa(len(data)) + "\r\n" + string(data) + "\r\n")
}

// API calls JetStream.
func (c *Conn) API(method string, in, out any) error {
	body := []byte{}
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = encoded
	}
	answer, err := c.Request("$JS.API."+method, body)
	if err != nil {
		return err
	}
	var problem struct {
		Error *struct {
			Description string `json:"description"`
		} `json:"error"`
	}
	if err := json.Unmarshal(answer.Data, &problem); err != nil {
		return errors.New("the answer of JetStream is not JSON")
	}
	if problem.Error != nil {
		return errors.New(short(problem.Error.Description))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer.Data, out)
}
