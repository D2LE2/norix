package sandboxagents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const good = `id: own
name: Own
version: "1"
license: MIT
website: https://example.com
about: {en: One, es: Uno}
image: alpine:3.20
memory_mb: 128
folder: /root/work
install: "true"
providers: [{name: P, key: P_KEY, allow: ["p.example.com:443"], start: own}]
`

func TestAgents(t *testing.T) {
	all, err := All()
	if err != nil || len(all) != 2 {
		t.Fatalf("%v %v", all, err)
	}
	folder := t.TempDir()
	t.Setenv("NORIX_SANDBOX_AGENTS_DIR", folder)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("own.yaml", good)
	write("aider.yaml", strings.Replace(good, "id: own", "id: aider", 1))
	agent, err := ByID("own")
	if err != nil || agent.Providers[0].Allow[0] != "p.example.com:443" {
		t.Errorf("own: %+v %v", agent, err)
	}
	if agent, err := ByID("aider"); err != nil || agent.Name != "Own" {
		t.Errorf("one that replaces: %+v %v", agent, err)
	}
	if _, err := ByID("none"); err == nil {
		t.Error("an agent that does not exist")
	}
	if _, err := agent.ProviderFor(func(string) bool { return false }); err == nil || !strings.Contains(err.Error(), "P_KEY") {
		t.Errorf("without a key: %v", err)
	}
	// A file that is wrong says which one and what.
	for change, want := range map[string]string{
		"id: own|id: Own Agent":            "field id",
		"image: alpine:3.20|":              "field image",
		"version: \"1\"|version: latest":   "field version",
		"key: P_KEY, |":                    "providers[0].key",
		"folder: /root/work|folder: work":  "field folder",
		"license: MIT|licence: MIT":        "licence",
		"memory_mb: 128|memory_mb: plenty": "memory_mb: plenty",
	} {
		from, to, _ := strings.Cut(change, "|")
		write("own.yaml", strings.Replace(good, from, to, 1))
		_, err := All()
		if want == "memory_mb: plenty" {
			want = "plenty"
		}
		if err == nil || !strings.Contains(err.Error(), "own.yaml") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", change, err)
		}
	}
}
