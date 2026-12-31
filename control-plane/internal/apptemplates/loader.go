package apptemplates

import (
	"crypto/rand"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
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
	// Required values have no safe default: the person must write one.
	Required bool `yaml:"required"`
	// Generate makes a random value when the person leaves it empty.
	Generate bool `yaml:"generate"`
}

// Volume keeps a folder of the container when it is replaced.
type Volume struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
}

// Template is the on-disk YAML shape for a starter app (#54).
type Template struct {
	ID                  string   `yaml:"id"`
	Name                string   `yaml:"name"`
	Category            string   `yaml:"category"`
	Description         string   `yaml:"description"`
	Image               string   `yaml:"image"`
	ContainerPort       int32    `yaml:"container_port"`
	CPUShares           int32    `yaml:"cpu_shares"`
	MemoryLimitMB       int64    `yaml:"memory_limit_mb"`
	DefaultWorkloadName string   `yaml:"default_workload_name"`
	Env                 []EnvVar `yaml:"env"`
	Volumes             []Volume `yaml:"volumes"`
	// Database is the engine that the app needs: postgres, mysql or mariadb. Norix creates it, and the
	// variables read it as {db.url}, {db.host}, {db.port}, {db.user}, {db.password} and {db.name}.
	Database string `yaml:"database"`
	// Readiness is how Norix checks that the application answers: "http" (the default) or "tcp".
	Readiness string `yaml:"readiness"`
	Notes     string `yaml:"notes"`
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
	switch tpl.Readiness {
	case "":
		tpl.Readiness = "http"
	case "http", "tcp":
	default:
		return fmt.Errorf("readiness must be http or tcp")
	}
	switch tpl.Database {
	case "", "postgres", "mysql", "mariadb":
	default:
		return fmt.Errorf("database must be postgres, mysql or mariadb")
	}
	usesDatabase := false
	for _, e := range tpl.Env {
		usesDatabase = usesDatabase || e.FromDatabase()
	}
	if usesDatabase != (tpl.Database != "") {
		return fmt.Errorf("database and the variables that read it go together")
	}
	if name := tpl.Image[strings.LastIndex(tpl.Image, "/")+1:]; !strings.Contains(name, ":") || strings.HasSuffix(name, ":latest") {
		return fmt.Errorf("image %q needs a version", tpl.Image)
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

// FromDatabase is true for a variable that reads the database of the app.
func (e EnvVar) FromDatabase() bool { return strings.Contains(e.Value, "{db.") }

// NeedsDatabase is false when the person already wrote the address of theirs.
func (t Template) NeedsDatabase(overrides map[string]string) bool {
	for _, e := range t.Env {
		if e.FromDatabase() && strings.TrimSpace(overrides[e.Key]) == "" {
			return true
		}
	}
	return false
}

// DatabaseValues are the parts of the address of a database, with the names that the templates use.
func DatabaseValues(address string) (map[string]string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("the address of the database is not valid") // never with it: it has the password
	}
	password, _ := parsed.User.Password()
	return map[string]string{
		"{db.url}": address, "{db.host}": parsed.Hostname(), "{db.port}": parsed.Port(), "{db.user}": parsed.User.Username(),
		"{db.password}": password, "{db.name}": strings.TrimPrefix(parsed.Path, "/"),
	}, nil
}

// EnvMap builds the variables of the application: defaults, then overrides, then generated secrets.
// database has the values of DatabaseValues, or is nil.
func (t Template) EnvMap(overrides, database map[string]string) (map[string]string, error) {
	out := make(map[string]string)
	for _, e := range t.Env {
		if k := strings.TrimSpace(e.Key); k != "" {
			out[k] = e.Value
			for name, value := range database {
				out[k] = strings.ReplaceAll(out[k], name, value)
			}
		}
	}
	for k, v := range overrides {
		if k = strings.TrimSpace(k); k != "" {
			out[k] = v
		}
	}
	for _, e := range t.Env {
		k := strings.TrimSpace(e.Key)
		switch {
		case strings.TrimSpace(out[k]) != "":
		case e.Required:
			return nil, fmt.Errorf("%s is required", k)
		case e.Generate:
			out[k] = strings.ToLower(rand.Text() + rand.Text())
		default:
			// Nobody set it. Some images do not start with an empty value (Vaultwarden and DOMAIN).
			delete(out, k)
		}
	}
	return out, nil
}
