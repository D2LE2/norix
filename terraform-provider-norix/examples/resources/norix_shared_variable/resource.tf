# For all the apps of a project
resource "norix_shared_variable" "sentry" {
  project_id = norix_project.shop.id
  key        = "SENTRY_DSN"
  value      = var.sentry_dsn
}

# For the whole organization. The panel shows its value.
resource "norix_shared_variable" "region" {
  key    = "REGION"
  value  = "eu"
  secret = false
}
