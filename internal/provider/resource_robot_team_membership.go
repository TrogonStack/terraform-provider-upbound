package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

type robotTeamMembershipResource struct{ resourceBase }

func newRobotTeamMembershipResource() resource.Resource {
	return &robotTeamMembershipResource{resourceBase: resourceBase{kind: "robot_team_membership"}}
}

func (r *robotTeamMembershipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages one robot's membership in one team. Other team memberships are preserved.",
		Attributes: map[string]schema.Attribute{
			"id":       resourceID(),
			"robot_id": immutableString("Robot account identifier."),
			"team_id":  immutableString("Team identifier."),
		},
	}
}
