resource "norix_node" "madrid" {
  id   = "NODE_ID" # from data.norix_nodes
  zone = "madrid"

  labels = {
    disk = "ssd"
  }
}
