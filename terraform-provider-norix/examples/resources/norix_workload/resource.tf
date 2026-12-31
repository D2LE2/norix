variable "stripe_key" {
  type      = string
  sensitive = true
}

resource "norix_workload" "web" {
  project_id      = norix_project.shop.id
  name            = "web"
  image_or_source = "nginx:1.29-alpine"
  container_port  = 80

  env_vars = {
    LOG_LEVEL  = "info"
    STRIPE_KEY = var.stripe_key
  }
}

# From Git: each apply that changes it builds it again.
resource "norix_workload" "api" {
  project_id     = norix_project.shop.id
  name           = "api"
  source_kind    = "git"
  git_url        = "https://github.com/example/api.git"
  git_ref        = "main"
  container_port = 8080
}
