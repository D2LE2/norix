package sandboxkits

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAll(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, kit := range all {
		kinds[kit.Kind]++
		if kit.Env()[Variable] != kit.ID || kit.HasScreen() != (kit.Env()["DISPLAY"] != "") {
			t.Errorf("%s: %v", kit.ID, kit.Env())
		}
	}
	if kinds[Browser] != 1 || kinds[Desktop] != 1 || kinds[MCP] < 2 {
		t.Errorf("the kits: %v", kinds)
	}
}

func TestOwnKits(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("NORIX_SANDBOX_KITS_DIR", folder)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, "own.yaml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	good := `{id: browser, kind: browser, name: Mine, version: "2", license: MIT, website: "https://example.com", about: {en: a, es: b}, image: mine, memory_mb: 1, ready: "true", start: sleep 1}`
	write(good)
	if kit, err := ByID("browser"); err != nil || kit.Name != "Mine" {
		t.Errorf("one of the folder is before the one of Norix: %+v %v", kit, err)
	}
	for change, want := range map[string]string{
		`kind: browser->kind: car`: "kind", `version: "2"->version: latest`: "version", `es: b->fr: b`: "about", `name: Mine->nombre: Mine`: "nombre", `start: sleep 1->start: ""`: "start",
	} {
		old, fresh, _ := strings.Cut(change, "->")
		write(strings.Replace(good, old, fresh, 1))
		if _, err := All(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", change, err)
		}
	}
}
