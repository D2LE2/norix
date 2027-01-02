package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

func gitHubSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestSignedDelivery(t *testing.T) {
	// The example of https://github.com/standard-webhooks/standard-webhooks
	const secret, id = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek"
	body, at := []byte(`{"test": 2432232314}`), time.Unix(1614265330, 0)
	signed := func(change func(http.Header)) http.Header {
		header := http.Header{}
		header.Set("webhook-id", id)
		header.Set("webhook-timestamp", "1614265330")
		header.Set("webhook-signature", "v1,AAAA v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=")
		if change != nil {
			change(header)
		}
		return header
	}
	if got, ok := signedDelivery(secret, signed(nil), body, at.Add(time.Minute)); !ok || got != "webhook:"+id {
		t.Errorf("a good one: %s %v", got, ok)
	}
	for name, it := range map[string]struct {
		header http.Header
		body   string
		now    time.Time
	}{
		"old":            {signed(nil), string(body), at.Add(6 * time.Minute)},
		"of tomorrow":    {signed(nil), string(body), at.Add(-6 * time.Minute)},
		"another body":   {signed(nil), `{"test": 1}`, at},
		"another id":     {signed(func(h http.Header) { h.Set("webhook-id", "other") }), string(body), at},
		"another time":   {signed(func(h http.Header) { h.Set("webhook-timestamp", "1614265331") }), string(body), at},
		"no id":          {signed(func(h http.Header) { h.Del("webhook-id") }), string(body), at},
		"no signature":   {http.Header{}, string(body), at},
		"a wrong one":    {signed(func(h http.Header) { h.Set("webhook-signature", "v1,AAAA") }), string(body), at},
		"GitHub, wrong":  {http.Header{"X-Hub-Signature-256": {gitHubSignature("other", body)}}, string(body), at},
		"GitHub, no alg": {http.Header{"X-Hub-Signature-256": {strings.TrimPrefix(gitHubSignature(secret, body), "sha256=")}}, string(body), at},
	} {
		if _, ok := signedDelivery(secret, it.header, []byte(it.body), it.now); ok {
			t.Errorf("%s is accepted", name)
		}
	}
	// GitHub does not sign the id, so the content says if it is the same one.
	header := http.Header{"X-Hub-Signature-256": {gitHubSignature(secret, body)}, "X-Github-Delivery": {"1"}}
	first, ok := signedDelivery(secret, header, body, at)
	header.Set("X-GitHub-Delivery", "2")
	again, _ := signedDelivery(secret, header, body, at)
	if !ok || first != again || !strings.HasPrefix(first, "content:") {
		t.Errorf("of GitHub: %s %s %v", first, again, ok)
	}
}

// A webhook from the outside, until the run is saved. Who runs it is in sandbox_live_triggers_test.go.
func TestSandboxTriggerHook(t *testing.T) {
	f := newAPIFixture(t)
	project, _ := f.project("hooks")
	_, token := f.login(f.org, "owner")
	call := func(method, body string) (int, map[string]any) {
		t.Helper()
		status, text := f.call(token, "SandboxService/"+method, body)
		answer := map[string]any{}
		_ = json.Unmarshal([]byte(text), &answer)
		return status, answer
	}
	hook := func(path string, header map[string]string, body string) (int, map[string]string) {
		t.Helper()
		mux := http.NewServeMux()
		mux.HandleFunc("POST /hooks/sandbox/{triggerID}", SandboxTriggerHook(f.app, f.system))
		request := httptest.NewRequest("POST", path, strings.NewReader(body))
		for name, value := range header {
			request.Header.Set(name, value)
		}
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, request)
		answer := map[string]string{}
		_ = json.Unmarshal(recorder.Body.Bytes(), &answer)
		return recorder.Code, answer
	}
	create := func(more string) map[string]any {
		t.Helper()
		status, answer := call("CreateSandboxTrigger", `{"name":"issues","sandbox":{"projectId":"`+project+`","egressMode":"deny"},"command":["cat"]`+more+`}`)
		if status != http.StatusOK {
			t.Fatalf("create: %d %v", status, answer)
		}
		return answer
	}
	for more, want := range map[string]string{
		``: "choose one",
		`,"webhook":{},"cron":{"schedule":"* * * * *"}`:                  "choose one",
		`,"cron":{"schedule":"often"}`:                                   "",
		`,"webhook":{},"variables":{"NORIX_X":"a"}`:                      "cannot start with NORIX_",
		`,"webhook":{},"resultUrl":"http://127.0.0.1/x"`:                 "cannot be used",
		`,"nats":{"address":"http://queue:4222","stream":"S"}`:           "nats://",
		`,"nats":{"address":"nats://me:secret@queue:4222","stream":"S"}`: "without a password",
		`,"nats":{"address":"nats://queue:4222"}`:                        "name of the stream",
		`,"webhook":{},"artifacts":["relative"]`:                         "whole path",
	} {
		status, answer := call("CreateSandboxTrigger", `{"name":"wrong","sandbox":{"projectId":"`+project+`"},"command":["cat"]`+more+`}`)
		if message := fmt.Sprint(answer["message"]); status == http.StatusOK || !strings.Contains(message, want) {
			t.Errorf("%s: %d %s", more, status, message)
		}
	}
	made := create(`,"webhook":{"events":["issues"]},"variables":{"TITLE":"issue.title","LABEL":"issue.labels.1.name","ALL":"issue","NONE":"a.b"},"resultUrl":"https://1.1.1.1/done"`)
	secret, trigger := made["secret"].(string), made["trigger"].(map[string]any)
	path := trigger["path"].(string)
	if !strings.HasPrefix(secret, "whsec_") || made["resultSecret"] == secret || made["resultSecret"] == nil || strings.Contains(path, secret) {
		t.Fatalf("its secrets: %v", made)
	}
	if _, list := call("ListSandboxTriggers", `{}`); strings.Contains(fmt.Sprint(list), "whsec_") {
		t.Error("the list has the secrets")
	}

	body := `{"issue":{"title":"$(rm -rf /) ; 'x'","labels":[{"name":"a"},{"name":"b"}]}}`
	github := func(text string) map[string]string {
		return map[string]string{"X-Hub-Signature-256": gitHubSignature(secret, []byte(text)), "X-GitHub-Event": "issues"}
	}
	if status, answer := hook(path, map[string]string{"X-Hub-Signature-256": gitHubSignature("other", []byte(body)), "X-GitHub-Event": "issues"}, body); status != 401 {
		t.Errorf("a bad signature: %d %v", status, answer)
	}
	strange, _ := hook("/hooks/sandbox/00000000-0000-0000-0000-000000000000", github(body), body)
	if noID, _ := hook("/hooks/sandbox/x", github(body), body); strange != 401 || noID != 401 {
		t.Errorf("one that does not exist: %d %d", strange, noID)
	}
	status, first := hook(path, github(body), body)
	if status != 202 || first["status"] != "accepted" {
		t.Fatalf("the first time: %d %v", status, first)
	}
	if status, again := hook(path, github(body), body); status != 202 || again["status"] != "repeated" || again["run_id"] != first["run_id"] {
		t.Errorf("the second time: %d %v", status, again)
	}
	other := github(body)
	other["X-GitHub-Event"] = "push"
	if status, answer := hook(path, other, body); status != 202 || answer["status"] != "ignored" {
		t.Errorf("another event: %d %v", status, answer)
	}
	if status, _ := hook(path, github("not json"), "not json"); status != 422 {
		t.Errorf("not JSON: %d", status)
	}
	if status, _ := hook(path, nil, strings.Repeat("x", db.MaxRunInput+1)); status != 413 {
		t.Errorf("too large: %d", status)
	}
	standard := func(id string, at time.Time) map[string]string {
		stamp := strconv.FormatInt(at.Unix(), 10)
		signature, err := standardSignature(secret, id, stamp, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"webhook-id": id, "webhook-timestamp": stamp, "webhook-signature": signature, "X-GitHub-Event": "issues"}
	}
	if status, answer := hook(path, standard("m1", time.Now()), body); status != 202 || answer["status"] != "accepted" {
		t.Errorf("Standard Webhooks: %d %v", status, answer)
	}
	if status, _ := hook(path, standard("m2", time.Now().Add(-time.Hour)), body); status != 401 {
		t.Errorf("an old one: %d", status)
	}

	var env map[string]string
	var input []byte
	if err := f.system.QueryRow(t.Context(), `SELECT env, input FROM sandbox_runs WHERE id = $1::uuid`, first["run_id"]).Scan(&env, &input); err != nil {
		t.Fatal(err)
	}
	if env["TITLE"] != "$(rm -rf /) ; 'x'" || env["LABEL"] != "b" || !strings.HasPrefix(env["ALL"], `{"labels"`) || env["NONE"] != "" || env["NORIX_EVENT"] != "issues" || string(input) != body {
		t.Errorf("what it gets: %v %s", env, input)
	}

	id := trigger["id"].(string)
	if status, answer := call("PauseSandboxTrigger", `{"id":"`+id+`","paused":true}`); status != 200 {
		t.Errorf("pause: %d %v", status, answer)
	}
	if status, _ := hook(path, standard("m3", time.Now()), body); status != 409 {
		t.Errorf("paused: %d", status)
	}
	call("PauseSandboxTrigger", `{"id":"`+id+`"}`)
	old := secret
	_, renewed := call("RenewSandboxTriggerSecrets", `{"id":"`+id+`"}`)
	if status, _ := hook(path, standard("m4", time.Now()), body); status != 401 || renewed["secret"] == old {
		t.Errorf("the old secret: %d", status)
	}
	secret = renewed["secret"].(string)
	for n := range 97 {
		if status, answer := hook(path, standard(fmt.Sprint("full", n), time.Now()), body); status != 202 {
			t.Fatalf("%d: %d %v", n, status, answer)
		}
	}
	call("FireSandboxTrigger", `{"id":"`+id+`","input":"e30="}`)
	if status, answer := hook(path, standard("last", time.Now()), body); status != 429 {
		t.Errorf("full: %d %v", status, answer)
	}
	if status, answer := call("DeleteSandboxTrigger", `{"id":"`+id+`"}`); status != 200 {
		t.Errorf("delete: %d %v", status, answer)
	}
	if status, _ := hook(path, standard("m5", time.Now()), body); status != 401 {
		t.Errorf("deleted: %d", status)
	}
}

func TestSendResult(t *testing.T) {
	const secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	now := time.Now()
	status, problem := http.StatusOK, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if id, ok := signedDelivery(secret, r.Header, body, now); !ok || id != "webhook:run-1" {
			problem = "its signature is not good"
		}
		var message struct {
			Type string
			Data struct{ State, Stdout string }
		}
		if err := json.Unmarshal(body, &message); err != nil || message.Type != "sandbox.run.ended" || message.Data.State != "succeeded" || message.Data.Stdout != "42" {
			problem = string(body)
		}
		if status == http.StatusFound {
			w.Header().Set("Location", "http://169.254.169.254/")
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	result := db.RunResult{URL: server.URL, Secret: secret, Run: db.SandboxRun{ID: "run-1", State: "succeeded", Stdout: "42"}}
	here := gitssrf.Policy{Allowlist: []string{"127.0.0.1"}}
	if err := sendResult(t.Context(), result, here, now); err != nil || problem != "" {
		t.Errorf("a good one: %v %s", err, problem)
	}
	for _, status = range []int{http.StatusInternalServerError, http.StatusFound} {
		if err := sendResult(t.Context(), result, here, now); err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) {
			t.Errorf("%d: %v", status, err)
		}
	}
	if err := sendResult(t.Context(), result, gitssrf.Policy{}, now); err == nil {
		t.Error("it can reach this machine")
	}
}
