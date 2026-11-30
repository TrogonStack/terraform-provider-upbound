package provider

import (
	"context"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

type repositoryPermissionResource struct{ resourceBase }

func newRepositoryPermissionResource() resource.Resource {
	return &repositoryPermissionResource{resourceBase: resourceBase{kind: "repository_permission"}}
}

func (r *repositoryPermissionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages one team's permission on one package repository. Other team permissions are preserved.",
		Attributes: map[string]schema.Attribute{
			"id":           resourceID(),
			"organization": immutableString("Upbound organization slug."),
			"repository":   immutableString("Package repository name."),
			"team_id":      immutableString("Team identifier."),
			"role": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Repository permission: admin, read, write or view.",
				Validators:          []validator.String{repositoryRoleValidator{}},
			},
		},
	}
}

type repositoryPermissionModel struct {
	ID           types.String `tfsdk:"id"`
	Organization types.String `tfsdk:"organization"`
	Repository   types.String `tfsdk:"repository"`
	TeamID       types.String `tfsdk:"team_id"`
	Role         types.String `tfsdk:"role"`
}

func (r *repositoryPermissionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data repositoryPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	_, err := r.client.GetRepositoryPermission(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.Repository.ValueString())
	if err == nil {
		resp.Diagnostics.AddError("Repository permission already exists", "Import the existing permission before managing it with Terraform.")
		return
	}
	if !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to check repository permission", err.Error())
		return
	}
	if err := r.client.PutRepositoryPermission(upbound.WithCreateIntent(ctx), data.Organization.ValueString(), data.TeamID.ValueString(), data.Repository.ValueString(), data.Role.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unable to create repository permission", err.Error())
		return
	}
	data.ID = types.StringValue(data.Organization.ValueString() + "/" + data.TeamID.ValueString() + "/" + data.Repository.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if err := r.refresh(ctx, &data); err != nil {
		resp.Diagnostics.AddError("Unable to read created repository permission", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *repositoryPermissionResource) refresh(ctx context.Context, data *repositoryPermissionModel) error {
	found, err := r.client.GetRepositoryPermission(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.Repository.ValueString())
	if err != nil {
		return err
	}
	data.ID = types.StringValue(data.Organization.ValueString() + "/" + data.TeamID.ValueString() + "/" + data.Repository.ValueString())
	data.Role = types.StringValue(found.Role)
	return nil
}

func (r *repositoryPermissionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data repositoryPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.refresh(ctx, &data); err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read repository permission", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *repositoryPermissionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data repositoryPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.DeleteRepositoryPermission(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.Repository.ValueString()); err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete repository permission", err.Error())
	}
}

func (r *repositoryPermissionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIdentity(ctx, req, resp, "organization/team_id/repository", []string{"organization", "team_id", "repository"}, -1)
}

func (r *repositoryPermissionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data repositoryPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.PutRepositoryPermission(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.Repository.ValueString(), data.Role.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unable to update repository permission", err.Error())
		return
	}
	if err := r.refresh(ctx, &data); err != nil {
		resp.Diagnostics.AddError("Unable to read updated repository permission", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
