package provider

import (
	"context"
	"strconv"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type organizationResource struct{ resourceBase }

func newOrganizationResource() resource.Resource {
	return &organizationResource{resourceBase: resourceBase{kind: "organization"}}
}

func (r *organizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an Upbound organization and its display name. Import existing organizations before adoption. Use lifecycle prevent_destroy to protect the organization against replacement or deletion. Billing, subscription, and other organization settings are not changed.",
		Attributes: map[string]schema.Attribute{
			"id":           resourceID(),
			"name":         immutableString("Upbound organization slug. Changing it requires replacement."),
			"display_name": schema.StringAttribute{Required: true, MarkdownDescription: "Organization display name."},
		},
	}
}

type organizationModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
}

func (data *organizationModel) observe(found upbound.Organization) {
	data.ID = types.StringValue(found.ID)
	data.Name = types.StringValue(found.Name)
	data.DisplayName = types.StringValue(found.DisplayName)
}

func (r *organizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data organizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.CreateOrganization(ctx, data.Name.ValueString(), data.DisplayName.ValueString())
	if err != nil {
		if found.ID != "" {
			data.ID = types.StringValue(found.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		}
		resp.Diagnostics.AddError("Unable to create organization", err.Error())
		return
	}
	data.observe(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *organizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data organizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.GetOrganization(ctx, data.ID.ValueString())
	if err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read organization", err.Error())
		return
	}
	data.observe(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *organizationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data organizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	found, err := r.client.UpdateOrganization(ctx, data.ID.ValueString(), data.DisplayName.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to update organization", err.Error())
		return
	}
	data.observe(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *organizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data organizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.DeleteOrganization(ctx, data.ID.ValueString()); err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete organization", err.Error())
	}
}

func (r *organizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != req.ID {
		resp.Diagnostics.AddError("Invalid organization import identifier", "Use the organization's positive numeric identifier.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
