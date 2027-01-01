resource "norix_sandbox_template" "tools" {
  project_id = norix_project.shop.id
  name       = "tools"
  from       = "python"
  run        = ["pip install requests"]

  lifecycle {
    create_before_destroy = true
  }
}
