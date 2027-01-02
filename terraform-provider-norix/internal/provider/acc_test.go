package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// inProject is the import id of what lives in a project.
func inProject(name string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		attributes := state.RootModule().Resources[name].Primary.Attributes
		return attributes["project_id"] + "/" + attributes["id"], nil
	}
}

func TestAccNorixProjectWorkloadDomain(t *testing.T) {
	testAccPreCheck(t)
	endpoint := os.Getenv("NORIX_API")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080"
	}
	name := fmt.Sprintf("tf-acc-%d", os.Getpid())

	config := func(memory int, variables, more string) string {
		return fmt.Sprintf(`
provider "norix" {
  endpoint = %q
  token    = %q
}

resource "norix_project" "demo" {
  name = %q
}

resource "norix_workload" "app" {
  project_id      = norix_project.demo.id
  name            = "web"
  image_or_source = "nginx:alpine"
  source_kind     = "image"
  container_port  = 80
  replica_count   = 1
  memory_limit_mb = %d
  env_vars        = { %s }
  %s
}

resource "norix_domain" "local" {
  project_id  = norix_project.demo.id
  workload_id = norix_workload.app.id
  hostname    = "%s.localhost"
  tls_mode    = "internal"
}

data "norix_nodes" "all" {}
`, endpoint, os.Getenv("NORIX_TOKEN"), name, memory, variables, more, name)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(),
		CheckDestroy: func(*terraform.State) error {
			api, err := client.New(endpoint, os.Getenv("NORIX_TOKEN"))
			if err != nil {
				return err
			}
			projects, err := api.ListProjects(t.Context())
			for _, project := range projects {
				if project.Name == name {
					return fmt.Errorf("project %s is still there", name)
				}
			}
			return err
		},
		Steps: []resource.TestStep{
			{
				Config: config(512, `TOKEN = "s3cret", OLD = "1"`, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_project.demo", "name", name),
					resource.TestCheckResourceAttrSet("norix_project.demo", "id"),
					resource.TestCheckResourceAttr("norix_workload.app", "name", "web"),
					resource.TestCheckResourceAttrSet("norix_workload.app", "id"),
					resource.TestCheckResourceAttr("norix_workload.app", "status", "running"),
					resource.TestCheckResourceAttr("norix_workload.app", "idle_seconds", "0"),
					resource.TestCheckResourceAttrSet("norix_domain.local", "id"),
					resource.TestCheckResourceAttrSet("data.norix_nodes.all", "id"),
				),
			},
			{
				Config: config(256, `TOKEN = "s3cret"`, "idle_seconds = 600"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_workload.app", "memory_limit_mb", "256"),
					resource.TestCheckResourceAttr("norix_workload.app", "idle_seconds", "600"),
					resource.TestCheckResourceAttr("norix_workload.app", "status", "running"),
					resource.TestCheckResourceAttr("norix_workload.app", "env_vars.TOKEN", "s3cret"),
					resource.TestCheckNoResourceAttr("norix_workload.app", "env_vars.OLD"),
				),
			},
			{ResourceName: "norix_project.demo", ImportState: true, ImportStateVerify: true},
			{
				ResourceName: "norix_workload.app", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       inProject("norix_workload.app"),
				ImportStateVerifyIgnore: []string{"env_vars"}, // The server hides them.
			},
			{
				ResourceName: "norix_domain.local", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       inProject("norix_domain.local"),
				ImportStateVerifyIgnore: []string{"status"}, // It changes while the certificate arrives.
			},
		},
	})
}

// A database, a variable of the project and the labels of a node (#337).
func TestAccNorixDatabaseVariableNode(t *testing.T) {
	testAccPreCheck(t)
	endpoint := os.Getenv("NORIX_API")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080"
	}
	name := fmt.Sprintf("tf-acc-more-%d", os.Getpid())
	config := func(keep int, value, node string) string {
		return fmt.Sprintf(`
provider "norix" {
  endpoint = %q
  token    = %q
}

data "norix_nodes" "all" {}

resource "norix_project" "demo" {
  name = %q
}

resource "norix_database" "cache" {
  project_id      = norix_project.demo.id
  name            = "cache"
  engine          = "redis"
  backup_schedule = "0 3 * * *"
  backup_keep     = %d
  memory_limit_mb = %d
}

resource "norix_shared_variable" "color" {
  project_id = norix_project.demo.id
  key        = "COLOR"
  value      = %q
}

%s`, endpoint, os.Getenv("NORIX_TOKEN"), name, keep, 64*keep, value, node)
	}
	node := func(zone string, cordoned bool) string {
		return fmt.Sprintf(`
resource "norix_node" "first" {
  id       = [for n in data.norix_nodes.all.nodes : n.id if n.name != "control-plane"][0]
  zone     = %q
  cordoned = %t
  labels   = { disk = "ssd" }
}`, zone, cordoned)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config(3, "blue", node("tf-test", false)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_database.cache", "status", "ready"),
					resource.TestCheckResourceAttr("norix_database.cache", "backup_keep", "3"),
					resource.TestCheckResourceAttr("norix_database.cache", "memory_limit_mb", "192"),
					resource.TestMatchResourceAttr("norix_database.cache", "connection_uri", regexp.MustCompile("^redis://default:.+@")),
					resource.TestCheckResourceAttr("norix_node.first", "labels.disk", "ssd"),
				),
			},
			{ResourceName: "norix_database.cache", ImportState: true, ImportStateVerify: true, ImportStateIdFunc: inProject("norix_database.cache")},
			{ResourceName: "norix_shared_variable.color", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"value"}},
			{ResourceName: "norix_node.first", ImportState: true, ImportStateVerify: true},
			{
				Config: config(5, "red", node("tf-test", true)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_database.cache", "backup_keep", "5"),
					resource.TestCheckResourceAttr("norix_database.cache", "memory_limit_mb", "320"),
					resource.TestCheckResourceAttr("norix_shared_variable.color", "value", "red"),
					resource.TestCheckResourceAttr("norix_node.first", "cordoned", "true"),
				),
			},
			{Config: config(5, "red", node("default", false))},
			// Destroying the node would take it out of the panel, so Terraform only forgets it.
			{Config: config(5, "red", `
removed {
  from = norix_node.first
  lifecycle {
    destroy = false
  }
}`)},
		},
	})
}
