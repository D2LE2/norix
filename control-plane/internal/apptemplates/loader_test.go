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
	ids := map[string]bool{}
	for _, tpl := range templates {
		if tpl.ID == "" || tpl.Image == "" {
			t.Fatalf("invalid template: %+v", tpl)
		}
		ids[tpl.ID] = true
	}
	for _, want := range []string{
		"postgres", "uptime-kuma", "n8n", "rabbitmq", "gitea", "vaultwarden", "umami",
	} {
		if !ids[want] {
			t.Fatalf("missing template id %q", want)
		}
	}
}

// The port of an application is public: a password never has a default that everyone knows.
func TestNoTemplateHasAKnownPassword(t *testing.T) {
	templates, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range templates {
		for _, e := range tpl.Env {
			if e.Secret && e.Value != "" {
				t.Errorf("%s: %s has a default value", tpl.ID, e.Key)
			}
			if strings.Contains(e.Key, "PASS") && !e.Required {
				t.Errorf("%s: %s must be required", tpl.ID, e.Key)
			}
		}
	}
}

func TestEnvMap(t *testing.T) {
	tpl := Template{Env: []EnvVar{
		{Key: "PASSWORD", Secret: true, Required: true}, {Key: "KEY", Secret: true, Generate: true},
		{Key: "TOKEN", Secret: true}, {Key: "DOMAIN"}, {Key: "USER", Value: "app"},
	}}
	for _, empty := range []map[string]string{nil, {"PASSWORD": " "}} {
		if _, err := tpl.EnvMap(empty); err == nil || !strings.Contains(err.Error(), "PASSWORD is required") {
			t.Errorf("without a password: %v", err)
		}
	}
	one, err := tpl.EnvMap(map[string]string{"PASSWORD": "secret"})
	if err != nil {
		t.Fatal(err)
	}
	two, _ := tpl.EnvMap(map[string]string{"PASSWORD": "secret", "KEY": "mine"})
	_, token := one["TOKEN"]
	_, domain := one["DOMAIN"]
	if one["PASSWORD"] != "secret" || one["USER"] != "app" || len(one["KEY"]) < 40 || token || domain || two["KEY"] != "mine" {
		t.Errorf("variables: %v / %v", one, two)
	}
}

func TestValidateTemplateRejectsEmptyImage(t *testing.T) {
	err := validateTemplate(&Template{ID: "x", Name: "X", Image: ""})
	if err == nil || !strings.Contains(err.Error(), "image") {
		t.Fatalf("expected image error, got %v", err)
	}
}

// PostgreSQL does not speak HTTP: with the default check it was always "unready" (#589).
func TestReadiness(t *testing.T) {
	postgres, err := ByID("postgres")
	if err != nil || postgres.Readiness != "tcp" {
		t.Fatalf("postgres: %q, %v", postgres.Readiness, err)
	}
	gitea, err := ByID("gitea")
	if err != nil || gitea.Readiness != "http" {
		t.Fatalf("gitea: %q, %v", gitea.Readiness, err)
	}
	if err := validateTemplate(&Template{ID: "x", Name: "X", Image: "x", Readiness: "udp"}); err == nil {
		t.Fatal("an unknown check was accepted")
	}
}
