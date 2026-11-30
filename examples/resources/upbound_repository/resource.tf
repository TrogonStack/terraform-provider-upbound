resource "upbound_repository" "example" {
  organization = "example-org"
  name         = "provider-widgets"
  public       = true
  publish      = true

  lifecycle {
    prevent_destroy = true
  }
}
