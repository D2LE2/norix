package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccNorixProjectWorkloadDomain(t *testing.T) {
	testAccPreCheck(t)
	endpoint := os.Getenv("NORIX_API")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080"
	}
	name := fmt.Sprintf("tf-acc-%d", os.Getpid())

	config := func(memory int) string {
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
}

resource "norix_domain" "local" {
  project_id  = norix_project.demo.id
  workload_id = norix_workload.app.id
  hostname    = "%s.localhost"
  tls_mode    = "internal"
}

data "norix_nodes" "all" {}
`, endpoint, os.Getenv("NORIX_TOKEN"), name, memory, name)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config(512),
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
				Config: config(256),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("norix_workload.app", "memory_limit_mb", "256"),
					resource.TestCheckResourceAttr("norix_workload.app", "status", "running"),
				),
			},
		},
	})
}
