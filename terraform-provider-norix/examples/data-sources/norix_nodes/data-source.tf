data "norix_nodes" "all" {}

output "nodes" {
  value = data.norix_nodes.all.nodes[*].name
}
