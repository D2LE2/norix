package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// What lives longer than a sandbox (#477). test/smoke/sandboxes.sh runs it, because it needs a node for sandboxes.
func TestAccNorixSandboxes(t *testing.T) {
	testAccPreCheck(t)
	project := os.Getenv("NORIX_SANDBOX_PROJECT")
	if project == "" {
		t.Skip("NORIX_SANDBOX_PROJECT not set: run test/smoke/sandboxes.sh")
	}
	config := func(step string, size int, isolation, allow string) string {
		return fmt.Sprintf(`
resource "norix_sandbox_template" "tools" {
  project_id = %[1]q
  name       = "terraform"
  run        = [%[2]q]
  egress_allow = ["example.com:443"]
  memory_mb  = 128
  env        = { COLOR = "blue" }

  lifecycle {
    create_before_destroy = true
  }
}

resource "norix_sandbox_pool" "tools" {
  project_id = %[1]q
  template   = norix_sandbox_template.tools.name
  size       = %[3]d
}

resource "norix_sandbox_policy" "all" {
  isolation    = %[4]s
  egress_mode  = "restricted"
  egress_allow = %[5]s
}

data "norix_sandbox_templates" "all" {
  project_id = %[1]q
  depends_on = [norix_sandbox_template.tools]
}
`, project, step, size, isolation, allow)
	}
	const template, pool, policy = "norix_sandbox_template.tools", "norix_sandbox_pool.tools", "norix_sandbox_policy.all"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config("echo one > /root/file", 1, "null", `["@python", "example.com:443"]`), // It also checks that a second plan is empty.
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(template, "reference", "terraform@1"),
					resource.TestCheckResourceAttr(template, "from", "blank"),
					resource.TestCheckResourceAttrSet(template, "tier"),
					resource.TestCheckResourceAttr(pool, "memory_mb", "128"),
					resource.TestCheckResourceAttr(policy, "id", "organization"),
					resource.TestCheckResourceAttrSet(policy, "egress_addresses.1"),
					resource.TestCheckResourceAttr("data.norix_sandbox_templates.all", "templates.0.name", "terraform"),
				),
			},
			{
				ResourceName: template, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: inProject(template),
				ImportStateVerifyIgnore: []string{"env", "egress_allow"},
			},
			{ResourceName: pool, ImportState: true, ImportStateVerify: true},
			{ResourceName: policy, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"egress_allow"}},
			{
				Config: config("echo one > /root/file", 2, "null", `["example.com:443"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(template, plancheck.ResourceActionNoop),
					plancheck.ExpectResourceAction(pool, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(policy, plancheck.ResourceActionUpdate),
				}},
				Check: resource.TestCheckResourceAttr(policy, "egress_addresses.0", "example.com:443"),
			},
			{
				Config: config("echo two > /root/file", 2, "null", `["example.com:443"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(template, plancheck.ResourceActionCreateBeforeDestroy),
				}},
				Check: resource.TestCheckResourceAttr(template, "reference", "terraform@2"),
			},
			{Config: config("echo why; exit 3", 2, "null", `["example.com:443"]`), ExpectError: regexp.MustCompile("(?s)the build failed.*why")},
			// No node here may have it. The rules are saved, and it is a new sandbox that gets the error.
			{Config: config("echo two > /root/file", 2, `"require-microvm"`, `["example.com:443"]`)},
		},
	})
}
