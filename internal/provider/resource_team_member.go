package provider

import "github.com/hashicorp/terraform-plugin-framework/resource"

func newTeamMemberResource() resource.Resource {
	return &humanMembershipResource{resourceBase: resourceBase{kind: "team_member"}, team: true}
}
