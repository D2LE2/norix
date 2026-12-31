resource "norix_database" "main" {
  project_id      = norix_project.shop.id
  name            = "main"
  engine          = "postgres"
  backup_schedule = "0 3 * * *"

  lifecycle {
    prevent_destroy = true
  }
}

resource "norix_workload" "web" {
  project_id      = norix_project.shop.id
  name            = "web"
  image_or_source = "example/shop:1.4.2"

  env_vars = {
    DATABASE_URL = norix_database.main.connection_uri
  }
}
