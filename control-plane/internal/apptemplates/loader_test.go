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
			if e.FromDatabase() {
				continue // Norix makes that password
			}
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
		if _, err := tpl.EnvMap(empty, nil); err == nil || !strings.Contains(err.Error(), "PASSWORD is required") {
			t.Errorf("without a password: %v", err)
		}
	}
	one, err := tpl.EnvMap(map[string]string{"PASSWORD": "secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	two, _ := tpl.EnvMap(map[string]string{"PASSWORD": "secret", "KEY": "mine"}, nil)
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
	for what, bad := range map[string]Template{
		"an unknown check":                {Image: "x:1", Readiness: "udp"},
		"an image without a version":      {Image: "registry:5000/x"},
		"the image of the last version":   {Image: "x:latest"},
		"a database that nobody reads":    {Image: "x:1", Database: "mysql"},
		"a variable without its database": {Image: "x:1", Env: []EnvVar{{Key: "URL", Value: "{db.url}"}}},
	} {
		bad.ID, bad.Name = "x", "X"
		if err := validateTemplate(&bad); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
}

func TestDatabaseOfATemplate(t *testing.T) {
	tpl := Template{Database: "mysql", Env: []EnvVar{{Key: "HOST", Value: "{db.host}:{db.port}"}, {Key: "PASSWORD", Value: "{db.password}", Secret: true}, {Key: "NAME", Value: "{db.name}"}}}
	values, err := DatabaseValues("mysql://norix:p4ss@norix-mdb-1:3306/shop_db")
	if err != nil {
		t.Fatal(err)
	}
	env, err := tpl.EnvMap(nil, values)
	if err != nil || env["HOST"] != "norix-mdb-1:3306" || env["PASSWORD"] != "p4ss" || env["NAME"] != "shop_db" {
		t.Fatalf("%v %v", env, err)
	}
	if !tpl.NeedsDatabase(map[string]string{"HOST": "mine"}) || tpl.NeedsDatabase(map[string]string{"HOST": "mine", "PASSWORD": "x", "NAME": "y"}) {
		t.Fatal("it needs one only when something is missing")
	}
}
