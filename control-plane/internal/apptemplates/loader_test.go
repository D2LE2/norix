package apptemplates

import (
	"strings"
	"testing"
)

func TestCatalogParsesEmbeddedTemplates(t *testing.T) {
	templates, err := Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if len(templates) < 10 {
		t.Fatalf("expected at least 10 templates, got %d", len(templates))
	}
	ids := map[string]bool{}
	for _, tpl := range templates {
		if tpl.ID == "" || tpl.Image == "" {
			t.Fatalf("invalid template: %+v", tpl)
		}
		ids[tpl.ID] = true
	}
	for _, want := range []string{
		"redis", "postgres", "uptime-kuma",
		"n8n", "minio", "rabbitmq", "gitea", "plausible",
		"vaultwarden", "umami",
	} {
		if !ids[want] {
			t.Fatalf("missing template id %q", want)
		}
	}
}

func TestByIDAndEnvMap(t *testing.T) {
	tpl, err := ByID("redis")
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	env := tpl.EnvMap(map[string]string{"REDIS_PASSWORD": "secret"})
	if env["REDIS_PASSWORD"] != "secret" {
		t.Fatalf("override not applied: %#v", env)
	}
}

func TestValidateTemplateRejectsEmptyImage(t *testing.T) {
	err := validateTemplate(&Template{ID: "x", Name: "X", Image: ""})
	if err == nil || !strings.Contains(err.Error(), "image") {
		t.Fatalf("expected image error, got %v", err)
	}
}