import {
  to = upbound_organization_member.example
  id = "example-org/42"
}

resource "upbound_organization_member" "example" {
  organization = "example-org"
  user_id      = 42
  role         = "member"

  lifecycle {
    prevent_destroy = true
  }
}
