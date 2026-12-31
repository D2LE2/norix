package provider

import (
	"fmt"
	"os"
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

	config := func(memory int, variables string) string {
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
}

resource "norix_domain" "local" {
  project_id  = norix_project.demo.id
  workload_id = norix_workload.app.id
  hostname    = "%s.localhost"
  tls_mode    = "internal"
}

data "norix_nodes" "all" {}
`, endpoint, os.Getenv("NORIX_TOKEN"), name, memory, variables, name)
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
				Config: config(512, `TOKEN = "s3cret", OLD = "1"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_project.demo", "name", name),
					resource.TestCheckResourceAttrSet("norix_project.demo", "id"),
					resource.TestCheckResourceAttr("norix_workload.app", "name", "web"),
					resource.TestCheckResourceAttrSet("norix_workload.app", "id"),
					resource.TestCheckResourceAttr("norix_workload.app", "status", "running"),
					resource.TestCheckResourceAttrSet("norix_domain.local", "id"),
					resource.TestCheckResourceAttrSet("data.norix_nodes.all", "id"),
				),
			},
			{
				Config: config(256, `TOKEN = "s3cret"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_workload.app", "memory_limit_mb", "256"),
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
