package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The provider says if a key is good, and no answer of it takes the key anywhere else.
func TestAskForModels(t *testing.T) {
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	var moved bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { moved = true }))
	defer elsewhere.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/moved/models":
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		case r.URL.Path != "/v1/models":
			w.WriteHeader(http.StatusNotFound)
		case r.Header.Get("x-api-key") == "good" && r.Header.Get("anthropic-version") != "", r.Header.Get("Authorization") == "Bearer good":
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("wrong key: " + r.Header.Get("Authorization")))
		}
	}))
	defer provider.Close()
	for _, c := range []struct{ provider, path, key, want string }{
		{"anthropic", "/v1", "good", "works"}, {"openai", "/v1", "good", "works"}, {"openai", "/v1", "bad-key", "key_refused"}, {"compatible", "/v1", "", "key_refused"},
		{"compatible", "/other", "good", "checking"}, {"compatible", "/moved", "good", "checking"},
	} {
		state, message := askForModels(t.Context(), db.SandboxModel{Provider: c.provider, Address: provider.URL + c.path}, c.key)
		if state != c.want || strings.Contains(message, "bad-key") {
			t.Errorf("%+v: %s %s", c, state, message)
		}
	}
	if moved {
		t.Error("the key went to another server")
	}
	// Without the permission of who runs the panel, it does not ask inside.
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "")
	if state, _ := askForModels(t.Context(), db.SandboxModel{Provider: "openai", Address: provider.URL + "/v1"}, "good"); state != "checking" {
		t.Errorf("the panel asked an address of its own server: %s", state)
	}
}

func TestAnAgentWithAModelNeedsNoKey(t *testing.T) {
	for provider, want := range map[string]string{"anthropic": "aider --model sonnet", "openai": "aider", "compatible": "aider"} {
		item, err := withSandboxAgent("aider", db.Sandbox{ModelID: "m", ModelProvider: provider, EgressAllow: []string{"github.com:443"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		// It does not reach the provider: the node does.
		if !slices.Equal(*item.AgentAllow, []string{"github.com:443"}) {
			t.Errorf("%s: %v", provider, *item.AgentAllow)
		}
		if db.ModelVariables(provider)["OPENAI_API_KEY"] == "" && provider != "anthropic" || want == "" {
			t.Errorf("%s has no variables", provider)
		}
	}
	if _, err := withSandboxAgent("aider", db.Sandbox{}, nil); err == nil {
		t.Error("an agent without a key and without a model")
	}
}
