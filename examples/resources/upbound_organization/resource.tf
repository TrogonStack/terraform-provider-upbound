resource "upbound_organization" "example" {
  name         = "example-org"
  display_name = "Example Organization"

  lifecycle {
    prevent_destroy = true
  }
}
