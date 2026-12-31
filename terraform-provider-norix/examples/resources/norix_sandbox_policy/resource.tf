resource "norix_sandbox_policy" "everybody" {
  isolation    = "require-gvisor"
  egress_mode  = "restricted"
  egress_allow = ["@python", "*.example.com"]
  approvals    = true
}
