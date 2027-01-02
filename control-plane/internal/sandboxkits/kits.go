// Package sandboxkits has what a sandbox can have ready inside: a browser, a desktop and servers of tools (MCP). Each one
// is a file: a new one needs no code. Norix does not have the programs: a template gets them from where their authors
// publish them, and its sandboxes start with them.
package sandboxkits

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed kits/*.yaml
var files embed.FS

const (
	Browser = "browser"
	Desktop = "desktop"
	MCP     = "mcp"

	// Variable says which one a sandbox has. It is in the template, so its copies and the templates made from it have it.
	Variable = "NORIX_KIT"
	// Display is where its programs show their windows.
	Display = ":1"
)

type Kit struct {
	ID           string            `yaml:"id"`
	Kind         string            `yaml:"kind"`
	Name         string            `yaml:"name"`
	Version      string            `yaml:"version"`
	License      string            `yaml:"license"`
	Website      string            `yaml:"website"`
	About        map[string]string `yaml:"about"` // By language.
	Image        string            `yaml:"image"`
	MemoryMB     int32             `yaml:"memory_mb"`
	Port         int32             `yaml:"port"` // Where its service answers: the browser, or MCP in /mcp. 0: none.
	Steps        []string          `yaml:"steps"`
	InstallAllow []string          `yaml:"install_allow"` // What the steps reach.
	Ready        string            `yaml:"ready"`
	Start        string            `yaml:"start"` // It does not end while the kit works.
}

// HasScreen says if it can be seen and used with the mouse and the keyboard.
func (k Kit) HasScreen() bool { return k.Kind == Browser || k.Kind == Desktop }

// Env is for its template.
func (k Kit) Env() map[string]string {
	env := map[string]string{Variable: k.ID}
	if k.HasScreen() {
		env["DISPLAY"] = Display
	}
	return env
}

var goodID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func parse(raw []byte) (kit Kit, err error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&kit); err != nil {
		return kit, err
	}
	for field, good := range map[string]bool{
		"id":        goodID.MatchString(kit.ID),
		"kind":      slices.Contains([]string{Browser, Desktop, MCP}, kit.Kind),
		"name":      kit.Name != "",
		"version":   kit.Version != "" && kit.Version != "latest",
		"license":   kit.License != "",
		"website":   strings.HasPrefix(kit.Website, "https://"),
		"about":     kit.About["en"] != "" && kit.About["es"] != "",
		"image":     kit.Image != "" && !strings.HasPrefix(kit.Image, "-"),
		"memory_mb": kit.MemoryMB > 0,
		"port":      kit.Port >= 0 && kit.Port <= 65535 && (kit.Kind != MCP || kit.Port > 0),
		"ready":     kit.Ready != "",
		"start":     kit.Start != "",
	} {
		if !good {
			err = errors.Join(err, fmt.Errorf("the field %s is missing or is not valid", field))
		}
	}
	return kit, err
}

// All are the ones of Norix and the ones of the folder NORIX_SANDBOX_KITS_DIR, by their id.
func All() ([]Kit, error) {
	inside, err := fs.Sub(files, "kits")
	if err != nil {
		return nil, err
	}
	folders := []fs.FS{inside}
	if own := os.Getenv("NORIX_SANDBOX_KITS_DIR"); own != "" {
		folders = append(folders, os.DirFS(own))
	}
	var all []Kit
	for _, folder := range folders {
		names, err := fs.Glob(folder, "*.yaml")
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			raw, err := fs.ReadFile(folder, name)
			if err != nil {
				return nil, fmt.Errorf("kit %s: %w", name, err)
			}
			kit, err := parse(raw)
			if err != nil {
				return nil, fmt.Errorf("kit %s: %w", name, err)
			}
			// One of the own folder replaces the one of Norix.
			all = append(slices.DeleteFunc(all, func(old Kit) bool { return old.ID == kit.ID }), kit)
		}
	}
	slices.SortFunc(all, func(a, b Kit) int { return strings.Compare(a.ID, b.ID) })
	return all, nil
}

func ByID(id string) (Kit, error) {
	all, err := All()
	if err != nil {
		return Kit{}, err
	}
	for _, kit := range all {
		if kit.ID == id {
			return kit, nil
		}
	}
	return Kit{}, fmt.Errorf("there is no kit %q", id)
}
