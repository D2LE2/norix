// Package auditstream sends the audit log to other systems as it is written (#485). Each event arrives at
// least once: the cursor of a sink moves only when the destination has accepted the events.
package auditstream

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	every    = 5 * time.Second
	sendTime = 20 * time.Second
	// One sink that is far behind leaves time to the others.
	batchesInATurn = 20
)

// Schema is part of each event. Another version means that something that a program could read has changed.
const Schema = "norix.audit.v1"

// Event is what every sink receives. docs/user/audit-export.md explains it.
type Event struct {
	Schema         string            `json:"schema"`
	ID             int64             `json:"id"`
	Time           string            `json:"time"`
	OrganizationID string            `json:"organization_id"`
	Action         string            `json:"action"`
	Actor          Actor             `json:"actor"`
	Resource       Resource          `json:"resource"`
	Details        map[string]string `json:"details"`
}

// Actor is empty when Norix did it alone.
type Actor struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type Resource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func eventOf(organizationID string, e db.AuditExportEvent) Event {
	details := e.Metadata
	if details == nil {
		details = map[string]string{}
	}
	return Event{
		Schema: Schema, ID: e.ID, Time: e.CreatedAt.UTC().Format(time.RFC3339Nano), OrganizationID: organizationID, Action: e.Action,
		Actor: Actor{e.ActorUserID, e.ActorEmail}, Resource: Resource{e.ResourceType, e.ResourceID}, Details: details,
	}
}

func jsonLines(events []Event) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	for _, event := range events {
		if err := encoder.Encode(event); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// Run sends what is new until ctx ends. Only the panel in charge does it.
func Run(ctx context.Context, systemPool *pgxpool.Pool, logger *slog.Logger) {
	var busy sync.Map // the sinks that are sending
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		sinks, err := db.DueAuditSinks(ctx, systemPool)
		if err != nil && ctx.Err() == nil {
			logger.Error("look for audit to send", "error", err)
		}
		for _, sink := range sinks {
			if _, taken := busy.LoadOrStore(sink.ID, true); taken {
				continue
			}
			go func() {
				defer busy.Delete(sink.ID)
				if err := Turn(ctx, systemPool, sink); err != nil && ctx.Err() == nil {
					logger.Error("send audit", "sink", sink.ID, "error", err)
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Turn sends what a sink has not received. The error is only of the database.
func Turn(ctx context.Context, systemPool *pgxpool.Pool, sink db.AuditSink) error {
	for range batchesInATurn {
		saved, last, err := db.AuditBatch(ctx, systemPool, sink)
		if err != nil || len(saved) == 0 {
			return err
		}
		events := make([]Event, len(saved))
		for i, event := range saved {
			events[i] = eventOf(sink.OrganizationID, event)
		}
		if err := Send(ctx, sink, events); err != nil {
			if ctx.Err() != nil {
				return nil // the next one in charge sends them
			}
			return db.AuditFailed(ctx, systemPool, sink, err.Error())
		}
		if err := db.AuditArrived(ctx, systemPool, &sink, last, len(events)); err != nil {
			return err
		}
	}
	return nil
}

// Send delivers some events, all or none. The errors are for a person, and have no address and no key.
func Send(ctx context.Context, sink db.AuditSink, events []Event) error {
	ctx, cancel := context.WithTimeout(ctx, sendTime)
	defer cancel()
	switch sink.Kind {
	case "webhook":
		return webhook(ctx, sink, events)
	case "syslog":
		return syslog(ctx, sink, events, nil)
	case "s3":
		body, err := jsonLines(events)
		if err != nil {
			return err
		}
		first, end := events[0], events[len(events)-1]
		return sink.Config.PutAuditObject(ctx, fmt.Sprintf("%s/%s-%d-%d.jsonl", sink.OrganizationID, strings.ReplaceAll(first.Time[:10], "-", "/"), first.ID, end.ID), body)
	}
	return errors.New("this panel does not know this kind of sink")
}

func webhook(ctx context.Context, sink db.AuditSink, events []Event) error {
	body, err := jsonLines(events)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, sink.Config.Address, bytes.NewReader(body))
	if err != nil {
		return errors.New("the address is not valid")
	}
	request.Header.Set("Content-Type", "application/x-ndjson")
	request.Header.Set("X-Norix-Signature", signature(sink.Config.SigningSecret, time.Now().Unix(), body))
	client := gitssrf.PolicyFromEnv().HTTPClient(sendTime)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return errors.New("the destination does not answer")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("the destination answered %d", response.StatusCode)
	}
	return nil
}

// signature is the same as the one of the log drains, in the agent.
func signature(secret string, stamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", stamp)
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", stamp, hex.EncodeToString(mac.Sum(nil)))
}

// syslog has no answer: what was on its way when a connection breaks can be lost. config is for the tests.
func syslog(ctx context.Context, sink db.AuditSink, events []Event, config *tls.Config) error {
	host, _, err := net.SplitHostPort(sink.Config.Address)
	if err != nil {
		return errors.New("the address is not valid")
	}
	if config == nil {
		config = &tls.Config{}
	}
	config = config.Clone()
	config.ServerName, config.MinVersion = host, tls.VersionTLS12
	plain, err := gitssrf.PolicyFromEnv().Dial(ctx, "tcp", sink.Config.Address)
	if err != nil {
		return errors.New("the destination does not answer")
	}
	defer plain.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = plain.SetDeadline(deadline)
	}
	connection := tls.Client(plain, config)
	if err := connection.HandshakeContext(ctx); err != nil {
		return errors.New("the destination has no valid certificate")
	}
	var out bytes.Buffer
	for _, event := range events {
		line, err := syslogLine(event)
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, "%d %s", len(line), line)
	}
	if _, err := connection.Write(out.Bytes()); err != nil {
		return errors.New("the connection broke")
	}
	if err := connection.CloseWrite(); err != nil {
		return errors.New("the connection broke")
	}
	// The other side closes when it has read everything.
	_ = plain.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _ = connection.Read(make([]byte, 64))
	return nil
}

// syslogLine is RFC 5424: facility "log audit", severity "notice", and the event as JSON.
func syslogLine(event Event) (string, error) {
	body, err := jsonLines([]Event{event})
	if err != nil {
		return "", err
	}
	at, err := time.Parse(time.RFC3339Nano, event.Time)
	if err != nil {
		return "", err
	}
	id := strings.Map(func(r rune) rune {
		if r <= ' ' || r > '~' {
			return '_'
		}
		return r
	}, event.Action)
	if len(id) > 32 {
		id = id[:32]
	}
	return fmt.Sprintf("<%d>1 %s - norix - %s - %s", 13*8+5, at.Format("2006-01-02T15:04:05.000000Z"), id, bytes.TrimSpace(body)), nil
}
