// Package sandboxagents has the coding agents that open in a sandbox (#647). Each one is a file: a new one needs
// no code. Norix does not have them inside: a sandbox installs its own from where its authors publish it.
package sandboxagents

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed agents/*.yaml
var files embed.FS

// Provider is a service of models that the agent can use. The person gives its key.
type Provider struct {
	Name  string   `yaml:"name"`
	Key   string   `yaml:"key"` // The variable.
	Allow []string `yaml:"allow"`
	Start string   `yaml:"start"`
}

type Agent struct {
	ID           string            `yaml:"id"`
	Name         string            `yaml:"name"`
	Version      string            `yaml:"version"`
	License      string            `yaml:"license"`
	Website      string            `yaml:"website"`
	About        map[string]string `yaml:"about"` // By language.
	Image        string            `yaml:"image"`
	MemoryMB     int32             `yaml:"memory_mb"`
	Folder       string            `yaml:"folder"`
	Env          map[string]string `yaml:"env"`
	Install      string            `yaml:"install"`
	InstallAllow []string          `yaml:"install_allow"` // Closed when the installation ends.
	Providers    []Provider        `yaml:"providers"`
}

var goodID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func parse(raw []byte) (agent Agent, err error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&agent); err != nil && !errors.Is(err, io.EOF) {
		return agent, err
	}
	needed := []struct {
		field string
		good  bool
	}{
		{"id", goodID.MatchString(agent.ID)},
		{"name", agent.Name != ""},
		{"version", agent.Version != "" && agent.Version != "latest"},
		{"license", agent.License != ""},
		{"website", strings.HasPrefix(agent.Website, "https://")},
		{"about", agent.About["en"] != "" && agent.About["es"] != ""},
		{"image", agent.Image != "" && !strings.HasPrefix(agent.Image, "-")},
		{"memory_mb", agent.MemoryMB > 0},
		{"folder", strings.HasPrefix(agent.Folder, "/")},
		{"install", strings.TrimSpace(agent.Install) != ""},
		{"providers", len(agent.Providers) > 0},
	}
	for i, provider := range agent.Providers {
		needed = append(needed, []struct {
			field string
			good  bool
		}{
			{fmt.Sprintf("providers[%d].name", i), provider.Name != ""},
			{fmt.Sprintf("providers[%d].key", i), provider.Key != ""},
			{fmt.Sprintf("providers[%d].allow", i), len(provider.Allow) > 0},
			{fmt.Sprintf("providers[%d].start", i), provider.Start != ""},
		}...)
	}
	for _, item := range needed {
		if !item.good {
			return agent, fmt.Errorf("the field %s is missing or is not valid", item.field)
		}
	}
	return agent, nil
}

// All are the ones of Norix and the ones of the folder NORIX_SANDBOX_AGENTS_DIR, by name.
func All() ([]Agent, error) {
	inside, err := fs.Sub(files, "agents")
	if err != nil {
		return nil, err
	}
	folders := []fs.FS{inside}
	if own := os.Getenv("NORIX_SANDBOX_AGENTS_DIR"); own != "" {
		folders = append(folders, os.DirFS(own))
	}
	var all []Agent
	for _, folder := range folders {
		names, err := fs.Glob(folder, "*.yaml")
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			raw, err := fs.ReadFile(folder, name)
			if err != nil {
				return nil, fmt.Errorf("agent %s: %w", name, err)
			}
			agent, err := parse(raw)
			if err != nil {
				return nil, fmt.Errorf("agent %s: %w", name, err)
			}
			// One of the own folder replaces the one of Norix.
			all = append(slices.DeleteFunc(all, func(old Agent) bool { return old.ID == agent.ID }), agent)
		}
	}
	slices.SortFunc(all, func(a, b Agent) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return all, nil
}

func ByID(id string) (Agent, error) {
	all, err := All()
	if err != nil {
		return Agent{}, err
	}
	for _, agent := range all {
		if agent.ID == id {
			return agent, nil
		}
	}
	return Agent{}, fmt.Errorf("there is no agent %q", id)
}

// ProviderFor is the first one whose key the person gave.
func (a Agent) ProviderFor(has func(key string) bool) (Provider, error) {
	var keys []string
	for _, provider := range a.Providers {
		if has(provider.Key) {
			return provider, nil
		}
		keys = append(keys, provider.Key)
	}
	return Provider{}, fmt.Errorf("%s needs the key of a model in one of these secrets: %s", a.Name, strings.Join(keys, ", "))
}
