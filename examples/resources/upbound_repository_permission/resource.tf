resource "upbound_repository_permission" "example" {
  organization = "example-org"
  repository   = "provider-widgets"
  team_id      = "team-id"
  role         = "write"
}
