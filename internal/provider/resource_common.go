package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

type resourceBase struct {
	kind   string
	client *upbound.Client
}

func (r *resourceBase) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind
}

func (r *resourceBase) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*upbound.Client)
	if !ok {
		resp.Diagnostics.AddError("Invalid provider client", "The resource requires the configured Upbound client.")
		return
	}
	r.client = client
}

func (r *resourceBase) ready(diagnostics *diag.Diagnostics) bool {
	if r.client == nil {
		diagnostics.AddError("Provider not configured", "Configure the Upbound provider before managing resources.")
		return false
	}
	return true
}

func (r *resourceBase) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Replacement required", "The Upbound API cannot update this resource. Changes to its configured attributes require replacement.")
}

func importIdentity(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, format string, attributes []string, idIndex int) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != len(attributes) {
		resp.Diagnostics.AddError("Invalid import identifier", "Use the format "+format+".")
		return
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\?#%\x00\r\n\t") {
			resp.Diagnostics.AddError("Invalid import identifier", "Use the format "+format+" with nonempty identifiers.")
			return
		}
	}
	identifier := req.ID
	if idIndex >= 0 {
		identifier = parts[idIndex]
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), identifier)...)
	for index, attribute := range attributes {
		if attribute != "id" {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attribute), parts[index])...)
		}
	}
}

func resourceID() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Stable resource identifier.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func immutableString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: description,
		Validators:          []validator.String{nonemptyStringValidator{}},
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

type nonemptyStringValidator struct{}

func (nonemptyStringValidator) Description(context.Context) string {
	return "The value must not be empty or whitespace."
}

func (v nonemptyStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (nonemptyStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.TrimSpace(req.ConfigValue.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty identifier", "The value must not be empty or whitespace.")
	}
}

type repositoryRoleValidator struct{}

func (repositoryRoleValidator) Description(context.Context) string {
	return "The permission must be admin, read, write or view."
}

func (v repositoryRoleValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (repositoryRoleValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	switch req.ConfigValue.ValueString() {
	case "admin", "read", "write", "view":
	default:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid repository permission", "The permission must be admin, read, write or view.")
	}
}
