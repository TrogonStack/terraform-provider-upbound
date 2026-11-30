package provider

import (
	"context"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

type robotResource struct{ resourceBase }

func newRobotResource() resource.Resource {
	return &robotResource{resourceBase: resourceBase{kind: "robot"}}
}

func (r *robotResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an Upbound robot account's metadata. This resource never creates, reads or stores robot tokens. Name and description changes require replacement because the management API has no robot update operation.",
		Attributes: map[string]schema.Attribute{
			"id":           resourceID(),
			"organization": immutableString("Upbound organization slug."),
			"name":         immutableString("Robot account name."),
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "Robot account description.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

type robotModel struct {
	ID           types.String `tfsdk:"id"`
	Organization types.String `tfsdk:"organization"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
}

func (r *robotResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data robotModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.CreateRobot(ctx, data.Organization.ValueString(), data.Name.ValueString(), data.Description.ValueString())
	if err != nil {
		if found.ID != "" {
			data.ID = types.StringValue(found.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		}
		resp.Diagnostics.AddError("Unable to create robot", err.Error())
		return
	}
	data.ID = types.StringValue(found.ID)
	data.Name = types.StringValue(found.Name)
	data.Description = types.StringValue(found.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *robotResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data robotModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.GetRobot(ctx, data.Organization.ValueString(), data.ID.ValueString())
	if err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read robot", err.Error())
		return
	}
	data.ID = types.StringValue(found.ID)
	data.Name = types.StringValue(found.Name)
	data.Description = types.StringValue(found.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *robotResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data robotModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.DeleteRobot(ctx, data.ID.ValueString()); err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete robot", err.Error())
	}
}

func (r *robotResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIdentity(ctx, req, resp, "organization/robot_id", []string{"organization", "id"}, 1)
}
