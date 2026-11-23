terraform {
  required_providers {
    norix = {
      source  = "xiron902224/norix"
      version = "0.1.0"
    }
  }
}

provider "norix" {
  endpoint = var.endpoint
  token    = var.token
}

variable "endpoint" {
  type    = string
  default = "http://127.0.0.1:8080"
}

variable "token" {
  type      = string
  sensitive = true
}

resource "norix_project" "demo" {
  name = "tf-basic"
}

resource "norix_workload" "web" {
  project_id      = norix_project.demo.id
  name            = "web"
  image_or_source = "nginx:alpine"
  source_kind     = "image"
  container_port  = 80
  replica_count   = 1
}

resource "norix_domain" "local" {
  project_id  = norix_project.demo.id
  workload_id = norix_workload.web.id
  hostname    = "tf-basic.localhost"
  tls_mode    = "internal"
}

data "norix_nodes" "all" {}

output "project_id" {
  value = norix_project.demo.id
}

output "workload_id" {
  value = norix_workload.web.id
}

output "node_count" {
  value = length(data.norix_nodes.all.nodes)
}
