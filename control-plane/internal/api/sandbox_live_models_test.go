package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A model whose key is nowhere inside, and whose use the node counts (#486).
func TestLiveSandboxModel(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		made := s.do("ConnectSandboxModel", object{"provider": "compatible", "address": "http://192.168.177.20:11434/v1", "key": "the-model-key", "name": "office " + s.tier, "dailyTokens": 365})
		model := made["model"].(object)
		id := model["id"].(string)
		defer s.call("DisconnectSandboxModel", object{"id": id})
		if model["state"] != "checking" || strings.Contains(fmt.Sprint(made), "the-model-key") {
			t.Errorf("connected: %v", made)
		}
		s.create(object{"egressMode": "deny", "modelId": id})
		ask := func(body string) string {
			return s.sh(`wget -T 20 -q -O - --header="Authorization: Bearer $OPENAI_API_KEY" --post-data='` + body + `' $OPENAI_BASE_URL/chat/completions 2>&1`)
		}
		month := func() object {
			s.Helper()
			use, _ := s.do("GetSandbox", object{})["sandbox"].(object)["model"].(object)
			month, _ := use["month"].(object)
			return month
		}
		// The node says it after the program has its answer.
		wait := func(what, field, want string) {
			s.Helper()
			for range 20 {
				if fmt.Sprint(month()[field]) == want {
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			s.Errorf("%s: %s is not %s: %v", what, field, want, month())
		}
		if got := ask(`{"model":"small"}`); !strings.Contains(got, "hello") {
			t.Fatalf("a request: %q", got)
		}
		wait("a whole answer", "requests", "1")
		if got := month(); got["input"] != "60" || got["cached"] != "40" || got["output"] != "20" {
			t.Errorf("what it used: %v", got)
		}
		// In parts. The program did not ask for the use, and does not see that Norix did.
		if got := ask(`{"model":"small","stream":true}`); !strings.Contains(got, "three") || !strings.Contains(got, "[DONE]") || strings.Contains(got, "prompt_tokens") {
			t.Errorf("an answer in parts: %q", got)
		}
		wait("an answer in parts", "input", "120")
		// Nobody knows what this one used, and it is not a zero.
		s.sh(`timeout 2 wget -q -O - --post-data='{"model":"slow","stream":true}' $OPENAI_BASE_URL/chat/completions; true`)
		wait("a program that went away", "unknownRequests", "1")

		if got := s.sh("(env; cat /proc/*/environ /proc/*/cmdline /etc/hosts /etc/resolv.conf /run/* /var/run/norix/*; grep -rl the-model /root /tmp /etc /var /opt /srv) 2>/dev/null | grep -c 'the-model[-]key'"); got != "0" {
			t.Errorf("the key is inside: %q", got)
		}
		for name, command := range map[string]string{
			"another path":   "wget -T 5 -q -O - http://model.norix:4180/v1/files",
			"without Norix":  "wget -T 5 -q -O - http://192.168.177.20:11434/v1/models",
			"not JSON":       "wget -T 5 -q -O - --post-data=x $OPENAI_BASE_URL/chat/completions",
			"the background": `wget -T 5 -q -O - --post-data='{"model":"small","background":true}' $OPENAI_BASE_URL/responses`,
		} {
			if got := s.exec(nil, "sh", "-c", command); got.code == 0 {
				t.Errorf("%s: %q", name, got.stdout)
			}
		}
		other := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier}
		other.create(object{"egressMode": "open"})
		if got := other.exec(nil, "sh", "-c", "wget -T 5 -q -O - --header='Host: model.norix' http://$(sed -n 's/nameserver //p' /etc/resolv.conf | head -n 1):4180/v1/models"); got.code == 0 {
			t.Errorf("another sandbox used the model: %q", got.stdout)
		}

		// What is left ends with one more, whose answer comes whole. The next one does not go out.
		if got := ask(`{"model":"small"}`); !strings.Contains(got, "hello") {
			t.Errorf("the last one: %q", got)
		}
		wait("the last one", "requests", "3")
		if got := ask(`{"model":"small"}`); !strings.Contains(got, "429") {
			t.Errorf("without budget: %q", got)
		}
		said := s.do("GetSandbox", object{})["sandbox"].(object)["model"].(object)
		if used, _ := said["usedUp"].(object); used["period"] != "day" {
			t.Errorf("its page does not say why: %v", said)
		}
		budget := s.do("ListSandboxModels", object{})["models"].([]any)[0].(object)["budgets"].([]any)[0].(object)
		s.do("SetSandboxModelBudget", object{"modelId": id, "budget": object{"id": budget["id"], "limit": 1000000}})
		if got := ask(`{"model":"small"}`); !strings.Contains(got, "hello") {
			t.Errorf("with more budget: %q", got)
		}

		// A key that the provider refuses: its answer, that has the key, does not come in.
		s.do("ChangeSandboxModel", object{"id": id, "key": "the-wrong-key"})
		if got := ask(`{"model":"small"}`); !strings.Contains(got, "502") || strings.Contains(got, "the-wrong") {
			t.Errorf("a wrong key: %q", got)
		}
		s.do("DisconnectSandboxModel", object{"id": id})
		if got := ask(`{"model":"small"}`); !strings.Contains(got, "403") {
			t.Errorf("without its model: %q", got)
		}
	})
}
