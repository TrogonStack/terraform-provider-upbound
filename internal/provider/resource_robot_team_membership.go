package provider

import (
	"context"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/types"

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

type robotTeamMembershipModel struct {
	ID      types.String `tfsdk:"id"`
	RobotID types.String `tfsdk:"robot_id"`
	TeamID  types.String `tfsdk:"team_id"`
}

func (r *robotTeamMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data robotTeamMembershipModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	exists, err := r.client.HasRobotTeamMembership(ctx, data.RobotID.ValueString(), data.TeamID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to check robot team membership", err.Error())
		return
	}
	if exists {
		resp.Diagnostics.AddError("Robot team membership already exists", "Import the existing membership before managing it with Terraform.")
		return
	}
	if err := r.client.AddRobotTeamMembership(ctx, data.RobotID.ValueString(), data.TeamID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unable to create robot team membership", err.Error())
		return
	}
	data.ID = types.StringValue(data.RobotID.ValueString() + "/" + data.TeamID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *robotTeamMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data robotTeamMembershipModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	exists, err := r.client.HasRobotTeamMembership(ctx, data.RobotID.ValueString(), data.TeamID.ValueString())
	if err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read robot team membership", err.Error())
		return
	}
	if !exists {
		resp.State.RemoveResource(ctx)
	}
}

func (r *robotTeamMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data robotTeamMembershipModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.DeleteRobotTeamMembership(ctx, data.RobotID.ValueString(), data.TeamID.ValueString()); err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete robot team membership", err.Error())
	}
}

func (r *robotTeamMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIdentity(ctx, req, resp, "robot_id/team_id", []string{"robot_id", "team_id"}, -1)
}
