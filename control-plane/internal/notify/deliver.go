// Package notify turns a stored event into a Slack, Discord, Telegram, generic webhook,
// or email message and sends it (#27).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/smtp"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

const maxAttempts = 6

// Summary is the one-line text of a message for a person: Slack, Discord, Telegram, and email.
func Summary(payload map[string]string) string {
	app := fmt.Sprintf("%q (%s)", payload["workload_name"], payload["project_name"])
	switch payload["event"] {
	case "test":
		return "This is a test. " + payload["message"]
	case "node.down":
		return fmt.Sprintf("The node %q does not answer: %s", payload["node_name"], payload["message"])
	case "node.disk_low":
		return fmt.Sprintf("The disk of the node %q is almost full: %s", payload["node_name"], payload["message"])
	case "sandbox.waits":
		return fmt.Sprintf("Project %s: %s. Answer in Norix, in Sandboxes.", payload["project_name"], payload["message"])
	case "sandbox.changed":
		text := fmt.Sprintf("Project %s: the sandbox %q is %s", payload["project_name"], payload["sandbox_name"], payload["state"])
		if payload["message"] != "" {
			text += ": " + payload["message"]
		}
		return text
	case "export.late":
		return "Something that Norix sends to another place is late: " + payload["message"]
	case "deploy.failed":
		return fmt.Sprintf("The app %s could not be deployed: %s", app, payload["message"])
	case "wake.failed":
		return fmt.Sprintf("The app %s does not wake up: %s", app, payload["message"])
	case "deploy.succeeded":
		return fmt.Sprintf("The app %s is deployed.", app)
	case "backup.failed", "job.failed", "replica.late": // the message has the name of the database or of the job
		return fmt.Sprintf("Project %s: %s", payload["project_name"], payload["message"])
	default:
		return payload["message"]
	}
}

// telegramAPI is a variable for the tests.
var telegramAPI = "https://api.telegram.org"

var telegramTarget = regexp.MustCompile(`^(\d+:[A-Za-z0-9_-]{20,})\s+(-?\d+|@[A-Za-z]\w{3,})$`)

// TelegramTarget splits "<token of the bot> <chat>". The chat is a number or the @name of a channel.
func TelegramTarget(target string) (token, chat string, err error) {
	parts := telegramTarget.FindStringSubmatch(strings.TrimSpace(target))
	if parts == nil {
		return "", "", errors.New("the token of the bot or the chat is not valid")
	}
	return parts[1], parts[2], nil
}

// EmailReady reports whether the panel has a mail server.
func EmailReady() bool {
	return strings.TrimSpace(os.Getenv("NORIX_SMTP_ADDR")) != "" && strings.TrimSpace(os.Getenv("NORIX_SMTP_FROM")) != ""
}

// Body returns the bytes to POST for a channel kind.
func Body(kind string, payload map[string]string) ([]byte, error) {
	switch kind {
	case "slack":
		return json.Marshal(map[string]string{"text": Summary(payload)})
	case "discord":
		return json.Marshal(map[string]string{"content": Summary(payload)})
	case "webhook":
		return json.Marshal(payload)
	default:
		return nil, fmt.Errorf("unsupported notification kind %q", kind)
	}
}

// NextAttempt is the backoff after a failed try. attempts is the count already used.
func NextAttempt(now time.Time, attempts int) time.Time {
	if attempts < 1 {
		attempts = 1
	}
	shift := attempts - 1
	if shift > 6 {
		shift = 6
	}
	return now.Add(30 * time.Second * time.Duration(1<<shift))
}

// GaveUp reports whether a failed delivery should stop retrying.
func GaveUp(attempts int) bool {
	return attempts >= maxAttempts
}

// Deliver sends one notification. policy is the SSRF check for webhook URLs.
func Deliver(ctx context.Context, kind, target string, payload map[string]string, policy gitssrf.Policy) error {
	switch kind {
	case "email":
		return sendEmail(target, "Norix: "+Summary(payload), emailBody(payload))
	case "webhook", "slack", "discord":
		body, err := Body(kind, payload)
		if err != nil {
			return err
		}
		return postJSON(ctx, target, body, policy)
	case "telegram":
		token, chat, err := TelegramTarget(target)
		if err != nil {
			return err
		}
		body, err := json.Marshal(map[string]string{"chat_id": chat, "text": Summary(payload)})
		if err != nil {
			return err
		}
		return postJSON(ctx, telegramAPI+"/bot"+token+"/sendMessage", body, policy)
	default:
		return fmt.Errorf("unsupported notification kind %q", kind)
	}
}

func emailBody(payload map[string]string) string {
	var b strings.Builder
	b.WriteString(Summary(payload))
	b.WriteString("\n\n")
	for _, key := range []string{"event", "project_name", "workload_name", "node_name", "message"} {
		if payload[key] == "" {
			continue
		}
		b.WriteString(key)
		b.WriteString(": ")
		b.WriteString(payload[key])
		b.WriteString("\n")
	}
	return b.String()
}

func postJSON(ctx context.Context, target string, body []byte, policy gitssrf.Policy) error {
	if err := policy.ValidateWebhookURL(target); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request")
	}
	req.Header.Set("Content-Type", "application/json")
	client := policy.HTTPClient(8 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return fmt.Errorf("redirects are not followed")
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("the destination does not answer")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("the destination answered %d", resp.StatusCode)
	}
	return nil
}

func sendEmail(to, subject, body string) error {
	addr := strings.TrimSpace(os.Getenv("NORIX_SMTP_ADDR"))
	from := strings.TrimSpace(os.Getenv("NORIX_SMTP_FROM"))
	if !EmailReady() {
		return fmt.Errorf("email notifications need NORIX_SMTP_ADDR and NORIX_SMTP_FROM")
	}
	subject = strings.Join(strings.Fields(subject), " ") // one line: a name must not add headers
	msg := strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")
	var auth smtp.Auth
	user := os.Getenv("NORIX_SMTP_USER")
	if user != "" {
		host := addr
		if i := strings.LastIndex(addr, ":"); i > 0 {
			host = addr[:i]
		}
		auth = smtp.PlainAuth("", user, os.Getenv("NORIX_SMTP_PASSWORD"), host)
	}
	if err := smtp.SendMail(addr, auth, from, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("the mail server did not accept the message")
	}
	return nil
}
