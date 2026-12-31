data "norix_sandbox_templates" "all" {}

output "ready" {
  value = [for t in data.norix_sandbox_templates.all.templates : "${t.name}@${t.version}" if t.state == "ready"]
}
