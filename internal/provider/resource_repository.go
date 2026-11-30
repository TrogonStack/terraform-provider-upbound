package provider

import (
	"context"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

type repositoryResource struct{ resourceBase }

func newRepositoryResource() resource.Resource {
	return &repositoryResource{resourceBase: resourceBase{kind: "repository"}}
}

func (r *repositoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an Upbound package repository. Import existing repositories before adoption. Visibility is immutable; use lifecycle prevent_destroy to protect a published repository against replacement or deletion.",
		Attributes: map[string]schema.Attribute{
			"id":           resourceID(),
			"organization": immutableString("Upbound organization slug."),
			"name":         immutableString("Package repository name."),
			"public": schema.BoolAttribute{
				Required:            true,
				MarkdownDescription: "Whether packages are anonymously readable. Changing visibility requires replacement.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"publish": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the repository is published in the Upbound Marketplace.",
			},
		},
	}
}

type repositoryModel struct {
	ID           types.String `tfsdk:"id"`
	Organization types.String `tfsdk:"organization"`
	Name         types.String `tfsdk:"name"`
	Public       types.Bool   `tfsdk:"public"`
	Publish      types.Bool   `tfsdk:"publish"`
}

func (r *repositoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data repositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	_, err := r.client.GetRepository(ctx, data.Organization.ValueString(), data.Name.ValueString())
	if err == nil {
		resp.Diagnostics.AddError("Repository already exists", "Import the existing repository before managing it with Terraform.")
		return
	}
	if !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to check repository", err.Error())
		return
	}
	if err := r.client.PutRepository(upbound.WithCreateIntent(ctx), data.Organization.ValueString(), data.Name.ValueString(), data.Public.ValueBool(), data.Publish.ValueBool()); err != nil {
		resp.Diagnostics.AddError("Unable to create repository", err.Error())
		return
	}
	data.ID = types.StringValue(data.Organization.ValueString() + "/" + data.Name.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if err := r.refresh(ctx, &data); err != nil {
		resp.Diagnostics.AddError("Unable to read created repository", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *repositoryResource) refresh(ctx context.Context, data *repositoryModel) error {
	found, err := r.client.GetRepository(ctx, data.Organization.ValueString(), data.Name.ValueString())
	if err != nil {
		return err
	}
	data.ID = types.StringValue(data.Organization.ValueString() + "/" + found.Name)
	data.Name = types.StringValue(found.Name)
	data.Public = types.BoolValue(found.Public)
	data.Publish = types.BoolValue(found.Publish)
	return nil
}

func (r *repositoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data repositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.refresh(ctx, &data); err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read repository", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *repositoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data repositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.DeleteRepository(ctx, data.Organization.ValueString(), data.Name.ValueString()); err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete repository", err.Error())
	}
}

func (r *repositoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIdentity(ctx, req, resp, "organization/repository", []string{"organization", "name"}, -1)
}

func (r *repositoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data repositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.client.PutRepository(ctx, data.Organization.ValueString(), data.Name.ValueString(), data.Public.ValueBool(), data.Publish.ValueBool()); err != nil {
		resp.Diagnostics.AddError("Unable to update repository", err.Error())
		return
	}
	if err := r.refresh(ctx, &data); err != nil {
		resp.Diagnostics.AddError("Unable to read updated repository", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
