package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/natsstream"
)

// From a delivery to its result (#495): a signed webhook, and a stream of a real NATS.
func TestLiveSandboxTriggers(t *testing.T) {
	queueAddress, queueKey := os.Getenv("NORIX_SMOKE_NATS"), os.Getenv("NORIX_SMOKE_NATS_TOKEN")
	eachTier(t, func(s *liveSandbox) {
		type result struct {
			signed bool
			data   map[string]any
		}
		results := make(chan result, 20)
		secrets := map[string]string{}
		receiver := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			var message struct{ Data map[string]any }
			_ = json.Unmarshal(body, &message)
			_, ok := signedDelivery(secrets[fmt.Sprint(message.Data["trigger_id"])], r.Header, body, time.Now())
			results <- result{ok, message.Data}
		}))
		defer receiver.Close()
		next := func(what string) map[string]any {
			s.Helper()
			select {
			case got := <-results:
				if !got.signed {
					s.Errorf("%s: its signature is not good", what)
				}
				return got.data
			case <-time.After(90 * time.Second):
				list := s.do("ListSandboxTriggers", object{})
				s.Fatalf("%s: no result. %v", what, list)
				return nil
			}
		}
		create := func(name, script string, more object) (id, path, secret string) {
			s.Helper()
			body := object{
				"name": fmt.Sprint(name, time.Now().UnixNano()), "command": []string{"sh", "-c", script}, "resultUrl": receiver.URL,
				"sandbox": object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "memoryMb": 128, "isolation": tierIsolation[s.tier], "secrets": object{"KEY": "the-secret-of-the-trigger"}},
			}
			for key, value := range more {
				body[key] = value
			}
			made := s.do("CreateSandboxTrigger", body)
			trigger := made["trigger"].(object)
			id = trigger["id"].(string)
			secrets[id] = made["resultSecret"].(string)
			s.atTheEnd("DeleteSandboxTrigger", id)
			path, _ = trigger["path"].(string)
			secret, _ = made["secret"].(string)
			return id, path, secret
		}

		id, path, secret := create("hook", `cat; echo " $TITLE $KEY $NORIX_EVENT"; env | grep -c NORIX_DELIVERY_ID`, object{"webhook": object{}, "variables": object{"TITLE": "issue.title"}})
		body := `{"issue":{"title":"$(id); hola"}}`
		send := func(signature string) string {
			request, err := http.NewRequestWithContext(s.Context(), "POST", s.url+path, strings.NewReader(body))
			s.must(err)
			request.Header.Set("X-Hub-Signature-256", signature)
			request.Header.Set("X-GitHub-Event", "issues")
			response, err := http.DefaultClient.Do(request)
			s.must(err)
			defer response.Body.Close()
			var answer struct{ Status string }
			_ = json.NewDecoder(response.Body).Decode(&answer)
			return fmt.Sprint(response.StatusCode, " ", answer.Status)
		}
		good := gitHubSignature(secret, []byte(body))
		if a, b, c := send(gitHubSignature("x", []byte(body))), send(good), send(good); a != "401 refused" || b != "202 accepted" || c != "202 repeated" {
			s.Errorf("the webhook: %s, %s, %s", a, b, c)
		}
		if got := next("the webhook"); got["state"] != "succeeded" || got["stdout"] != body+" $(id); hola *** issues\n1\n" {
			s.Errorf("its result: %v", got)
		}
		runs, _ := s.do("ListSandboxRuns", object{"id": "", "triggerId": id})["runs"].([]any)
		if len(runs) != 1 {
			s.Errorf("twice the same delivery: %v", runs)
		}

		if queueAddress == "" {
			s.Fatal("NORIX_SMOKE_NATS is missing: run test/smoke/sandboxes.sh")
		}
		connection, err := natsstream.Connect(s.Context(), queueAddress, natsstream.Options{Key: queueKey, Dial: new(net.Dialer).DialContext})
		s.must(err)
		defer connection.Close()
		stream := "WORK-" + s.tier
		api := func(method string, in, out any) {
			s.Helper()
			s.must(connection.API(method, in, out))
		}
		api("STREAM.CREATE."+stream, object{"name": stream, "subjects": []string{stream + ".>"}, "retention": "limits", "storage": "memory", "num_replicas": 1}, nil)
		defer func() { _ = connection.API("STREAM.DELETE."+stream, nil, nil) }()
		publish := func(text string) {
			s.Helper()
			_, err := connection.Request(stream+".new", []byte(text))
			s.must(err)
		}
		publish(`{"n":"before"}`) // Nobody asked for this one.
		id, _, _ = create("queue", `echo "$N"`, object{
			"nats": object{"address": queueAddress, "stream": stream, "subject": stream + ".new", "credentials": queueKey}, "variables": object{"N": "n"}, "maxConcurrency": 2,
		})
		publish("not JSON")
		publish(`{"n":1}`)
		publish(`{"n":2}`)
		got := map[any]bool{next("the first message")["stdout"]: true, next("the second message")["stdout"]: true}
		if !got["1\n"] || !got["2\n"] {
			s.Errorf("the messages: %v", got)
		}
		var info struct {
			NumPending    int `json:"num_pending"`
			NumAckPending int `json:"num_ack_pending"`
		}
		if api("CONSUMER.INFO."+stream+".norix-"+id, nil, &info); info.NumPending != 0 || info.NumAckPending != 0 {
			s.Errorf("messages without an answer: %+v", info)
		}
		s.do("PauseSandboxTrigger", object{"id": id, "paused": true})
		_, problem := s.call("CreateSandboxTrigger", object{"id": "", "name": "x", "command": []string{"true"}, "nats": object{"address": queueAddress, "stream": "S"}, "webhook": object{}, "sandbox": object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT")}})
		if !strings.Contains(problem, "choose one") {
			s.Errorf("two kinds: %q", problem)
		}
		select {
		case more := <-results:
			s.Errorf("a result that nobody waits for: %v", more)
		default:
		}
	})
}
