package apptemplates

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed templates/*.yaml
var templateFS embed.FS

// EnvVar is one default environment entry from a template YAML file.
type EnvVar struct {
	Key         string `yaml:"key"`
	Value       string `yaml:"value"`
	Secret      bool   `yaml:"secret"`
	Description string `yaml:"description"`
}

// Template is the on-disk YAML shape for a starter app (#54).
type Template struct {
	ID                   string   `yaml:"id"`
	Name                 string   `yaml:"name"`
	Category             string   `yaml:"category"`
	Description          string   `yaml:"description"`
	Image                string   `yaml:"image"`
	ContainerPort        int32    `yaml:"container_port"`
	CPUShares            int32    `yaml:"cpu_shares"`
	MemoryLimitMB        int64    `yaml:"memory_limit_mb"`
	DefaultWorkloadName  string   `yaml:"default_workload_name"`
	Env                  []EnvVar `yaml:"env"`
	Notes                string   `yaml:"notes"`
}

// Catalog loads all embedded templates sorted by name.
func Catalog() ([]Template, error) {
	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		return nil, fmt.Errorf("read templates: %w", err)
	}
	var out []Template
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		raw, err := templateFS.ReadFile("templates/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		var tpl Template
		if err := yaml.Unmarshal(raw, &tpl); err != nil {
			return nil, fmt.Errorf("parse %s: %w", entry.Name(), err)
		}
		if err := validateTemplate(&tpl); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		out = append(out, tpl)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ByID returns one template or an error.
func ByID(id string) (Template, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Template{}, fmt.Errorf("template id is required")
	}
	all, err := Catalog()
	if err != nil {
		return Template{}, err
	}
	for _, tpl := range all {
		if tpl.ID == id {
			return tpl, nil
		}
	}
	return Template{}, fmt.Errorf("template %q not found", id)
}

func validateTemplate(tpl *Template) error {
	if tpl == nil {
		return fmt.Errorf("template is nil")
	}
	tpl.ID = strings.TrimSpace(tpl.ID)
	tpl.Name = strings.TrimSpace(tpl.Name)
	tpl.Image = strings.TrimSpace(tpl.Image)
	if tpl.ID == "" {
		return fmt.Errorf("id is required")
	}
	if tpl.Name == "" {
		return fmt.Errorf("name is required")
	}
	if tpl.Image == "" {
		return fmt.Errorf("image is required")
	}
	if tpl.ContainerPort <= 0 {
		tpl.ContainerPort = 80
	}
	if tpl.CPUShares <= 0 {
		tpl.CPUShares = 512
	}
	if tpl.MemoryLimitMB <= 0 {
		tpl.MemoryLimitMB = 512
	}
	if strings.TrimSpace(tpl.DefaultWorkloadName) == "" {
		tpl.DefaultWorkloadName = tpl.ID
	}
	return nil
}

// EnvMap builds the workload env map, applying overrides (overrides win).
func (t Template) EnvMap(overrides map[string]string) map[string]string {
	out := make(map[string]string)
	for _, e := range t.Env {
		k := strings.TrimSpace(e.Key)
		if k == "" {
			continue
		}
		out[k] = e.Value
	}
	for k, v := range overrides {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}