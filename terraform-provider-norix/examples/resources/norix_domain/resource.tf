resource "norix_domain" "shop" {
  project_id  = norix_project.shop.id
  workload_id = norix_workload.web.id
  hostname    = "shop.example.com"
}
