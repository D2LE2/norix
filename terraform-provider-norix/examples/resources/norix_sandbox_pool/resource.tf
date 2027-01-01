resource "norix_sandbox_pool" "tools" {
  project_id = norix_project.shop.id
  template   = norix_sandbox_template.tools.name
  size       = 2
}
