package provider

import (
	"context"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

type teamResource struct{ resourceBase }

func newTeamResource() resource.Resource {
	return &teamResource{resourceBase: resourceBase{kind: "team"}}
}

func (r *teamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an Upbound organization team. Import existing teams before adoption. Team renaming requires replacement because the management API has no team update operation.",
		Attributes: map[string]schema.Attribute{
			"id":           resourceID(),
			"organization": immutableString("Upbound organization slug."),
			"name":         immutableString("Team display name."),
		},
	}
}

type teamModel struct {
	ID           types.String `tfsdk:"id"`
	Organization types.String `tfsdk:"organization"`
	Name         types.String `tfsdk:"name"`
}

func (r *teamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data teamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.CreateTeam(ctx, data.Organization.ValueString(), data.Name.ValueString())
	if err != nil {
		if found.ID != "" {
			data.ID = types.StringValue(found.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		}
		resp.Diagnostics.AddError("Unable to create team", err.Error())
		return
	}
	data.ID = types.StringValue(found.ID)
	data.Name = types.StringValue(found.Name)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *teamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data teamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.GetTeam(ctx, data.Organization.ValueString(), data.ID.ValueString())
	if err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read team", err.Error())
		return
	}
	data.ID = types.StringValue(found.ID)
	data.Name = types.StringValue(found.Name)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *teamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data teamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.DeleteTeam(ctx, data.ID.ValueString()); err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete team", err.Error())
	}
}

func (r *teamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIdentity(ctx, req, resp, "organization/team_id", []string{"organization", "id"}, 1)
}
