# A template with your packages, two sandboxes that wait for somebody, and what all of them can be.
terraform {
  required_providers {
    norix = {
      source = "D2LE2/norix"
    }
  }
}

provider "norix" {} # NORIX_API and NORIX_TOKEN

resource "norix_project" "agents" {
  name = "agents"
}

resource "norix_sandbox_policy" "agents" {
  project_id   = norix_project.agents.id
  egress_mode  = "restricted"
  egress_allow = ["@python"]
}

resource "norix_sandbox_template" "tools" {
  project_id   = norix_project.agents.id
  name         = "tools"
  from         = "python"
  run          = ["pip install requests"]
  egress_allow = ["@python"]
  depends_on   = [norix_sandbox_policy.agents]

  lifecycle {
    create_before_destroy = true
  }
}

resource "norix_sandbox_pool" "tools" {
  project_id = norix_project.agents.id
  template   = norix_sandbox_template.tools.name
  size       = 2
}

output "create" {
  value = "norix sandbox create --project ${norix_project.agents.id} --name one --template ${norix_sandbox_template.tools.name}"
}
