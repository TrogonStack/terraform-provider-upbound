resource "upbound_team_member" "example" {
  organization = "example-org"
  team_id      = "team-id"
  user_id      = 42
  role         = "member"
}
