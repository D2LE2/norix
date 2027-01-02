package api

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The events come while they happen, and so do the messages of who chose them (#443).
func TestWatchSandboxEvents(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("shop")
	other, _ := f.project("other")
	sandbox := func(project, name string) (id string) {
		t.Helper()
		f.must(f.system.QueryRow(f.ctx, `INSERT INTO sandboxes (organization_id, project_id, name, expires_at, state) VALUES ($1::uuid, $2::uuid, $3, NOW() + INTERVAL '1 hour', 'creating') RETURNING id::text`, f.org, project, name).Scan(&id))
		return id
	}
	move := func(id, state string) {
		t.Helper()
		_, err := f.system.Exec(f.ctx, `UPDATE sandboxes SET state = $2, state_message = 'why' WHERE id = $1::uuid`, id, state)
		f.must(err)
	}
	for name, kind := range map[string][2]string{"all": {"", "sandbox.changed"}, "of the shop": {project, "sandbox.changed"}, "another thing": {"", "deploy.failed"}} {
		_, err := db.UpsertNotificationChannel(f.ctx, f.app, f.org, db.NotificationChannelInput{ProjectID: kind[0], Name: name, Kind: "email", Target: "a@example.com", Events: []string{kind[1]}, Enabled: true}, db.AuditActor{})
		f.must(err)
	}

	type said struct {
		Event       *struct{ ID, Kind, Detail string }
		SandboxID   string
		SandboxName string
		After       string
	}
	// watch sends what comes, and closes the channel when the panel ends the stream.
	watch := func(token, body string) (messages chan said, problem chan string, stop func()) {
		t.Helper()
		ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
		frame := append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(body))), body...)
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, f.url+"/v1.SandboxService/WatchSandboxEvents", strings.NewReader(string(frame)))
		f.must(err)
		request.Header.Set("Content-Type", "application/connect+json")
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := http.DefaultClient.Do(request)
		f.must(err)
		messages, problem = make(chan said, 100), make(chan string, 1)
		go func() {
			defer response.Body.Close()
			defer close(messages)
			for {
				var head [5]byte
				if _, err := io.ReadFull(response.Body, head[:]); err != nil {
					problem <- err.Error()
					return
				}
				data := make([]byte, binary.BigEndian.Uint32(head[1:]))
				_, _ = io.ReadFull(response.Body, data)
				if head[0]&2 != 0 {
					problem <- string(data)
					return
				}
				var one said
				_ = json.Unmarshal(data, &one)
				messages <- one
			}
		}()
		return messages, problem, cancel
	}
	next := func(messages chan said) said {
		t.Helper()
		select {
		case one, ok := <-messages:
			if !ok {
				t.Fatal("the stream ended")
			}
			return one
		case <-time.After(10 * time.Second):
			t.Fatal("nothing comes")
		}
		return said{}
	}

	first := sandbox(project, "first")
	all, _, stop := watch(owner, `{}`)
	defer stop()
	if start := next(all); start.Event != nil || start.After == "" {
		t.Errorf("the first message: %+v", start)
	}
	one, end, stopOne := watch(owner, `{"id":"`+first+`","after":"-1"}`)
	defer stopOne()
	next(one)
	if got := next(one); got.Event == nil || got.Event.Kind != "creating" || got.SandboxName != "first" {
		t.Errorf("from the start: %+v", got)
	}
	move(first, "running")
	second := sandbox(other, "second")
	for _, want := range []string{first + " running why", second + " creating "} {
		if got := next(all); got.Event == nil || fmt.Sprintf("%s %s %s", got.SandboxID, got.Event.Kind, got.Event.Detail) != want {
			t.Errorf("want %s, got %+v", want, got.Event)
		}
	}
	running := next(one)
	move(first, "deleted")
	if got := next(one); got.Event.Kind != "deleted" {
		t.Errorf("only of one: %+v", got)
	}
	if problem := <-end; problem != "{}" {
		t.Errorf("the end with the sandbox: %s", problem)
	}
	// After a cut it goes on where it was.
	again, _, stopAgain := watch(owner, `{"id":"`+first+`","after":"`+running.After+`"}`)
	defer stopAgain()
	next(again)
	if got := next(again); got.Event.Kind != "deleted" {
		t.Errorf("after a cut: %+v", got)
	}
	if _, problem, stop := watch(stranger, `{"id":"`+first+`"}`); !strings.Contains(<-problem, "not_found") {
		t.Error("another organization looks at it")
		stop()
	}

	rows, err := f.system.Query(f.ctx, `SELECT c.name || ' ' || (o.payload->>'sandbox_name') || ' ' || (o.payload->>'state') FROM notification_outbox o JOIN notification_channels c ON c.id = o.channel_id WHERE o.organization_id = $1::uuid ORDER BY 1`, f.org)
	f.must(err)
	defer rows.Close()
	var messages []string
	for rows.Next() {
		var text string
		f.must(rows.Scan(&text))
		messages = append(messages, text)
	}
	if want := []string{"all first creating", "all first deleted", "all first running", "all second creating", "of the shop first creating", "of the shop first deleted", "of the shop first running"}; !slices.Equal(messages, want) {
		t.Errorf("the messages: %q", messages)
	}
}
