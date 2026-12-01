package provider

import (
	"context"
	"strconv"
	"strings"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type humanMembershipResource struct {
	resourceBase
	team bool
}

func newOrganizationMemberResource() resource.Resource {
	return &humanMembershipResource{resourceBase: resourceBase{kind: "organization_member"}}
}

func (r *humanMembershipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	description := "Manages an existing organization's human membership and role. Establish membership through Upbound invitation acceptance, then import it. Terraform does not send invitations."
	if r.team {
		description = "Manages one existing organization user's team membership and role. Other memberships are preserved."
	}
	roleDescription := "Organization membership role: owner or member. Current membership inventory is checked before removing or demoting its sole owner; this preflight does not lock other clients."
	if r.team {
		roleDescription = "Team membership role: owner or member."
	}
	attributes := map[string]schema.Attribute{
		"id": resourceID(), "organization": immutableString("Upbound organization slug."),
		"user_id": schema.Int64Attribute{Required: true, MarkdownDescription: "Positive Upbound user identifier. Email addresses are not stored.", Validators: []validator.Int64{positiveHumanUserValidator{}}, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
		"role":    schema.StringAttribute{Required: true, MarkdownDescription: roleDescription, Validators: []validator.String{humanMemberRoleValidator{}}},
	}
	if r.team {
		attributes["team_id"] = immutableString("Team identifier belonging to the selected organization.")
	}
	resp.Schema = schema.Schema{MarkdownDescription: description, Attributes: attributes}
}

type positiveHumanUserValidator struct{}

func (positiveHumanUserValidator) Description(context.Context) string {
	return "The user identifier must be positive."
}
func (v positiveHumanUserValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (positiveHumanUserValidator) ValidateInt64(_ context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	if !req.ConfigValue.IsNull() && !req.ConfigValue.IsUnknown() && req.ConfigValue.ValueInt64() <= 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid user identifier", "The user identifier must be positive.")
	}
}

type humanMemberRoleValidator struct{}

func (humanMemberRoleValidator) Description(context.Context) string {
	return "The membership role must be owner or member."
}
func (v humanMemberRoleValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (humanMemberRoleValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if role := req.ConfigValue.ValueString(); role != "owner" && role != "member" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid membership role", "The membership role must be owner or member.")
	}
}

type organizationMemberModel struct {
	ID           types.String `tfsdk:"id"`
	Organization types.String `tfsdk:"organization"`
	UserID       types.Int64  `tfsdk:"user_id"`
	Role         types.String `tfsdk:"role"`
}
type teamMemberModel struct {
	ID           types.String `tfsdk:"id"`
	Organization types.String `tfsdk:"organization"`
	TeamID       types.String `tfsdk:"team_id"`
	UserID       types.Int64  `tfsdk:"user_id"`
	Role         types.String `tfsdk:"role"`
}
type humanMembershipData struct {
	organizationMemberModel
	TeamID types.String
}
type humanMembershipInput interface {
	Get(context.Context, any) diag.Diagnostics
}

func (r *humanMembershipResource) model(ctx context.Context, input humanMembershipInput) (humanMembershipData, diag.Diagnostics) {
	if r.team {
		var m teamMemberModel
		diagnostics := input.Get(ctx, &m)
		return humanMembershipData{organizationMemberModel: organizationMemberModel{ID: m.ID, Organization: m.Organization, UserID: m.UserID, Role: m.Role}, TeamID: m.TeamID}, diagnostics
	}
	var m organizationMemberModel
	diagnostics := input.Get(ctx, &m)
	return humanMembershipData{organizationMemberModel: m}, diagnostics
}
func (r *humanMembershipResource) setState(ctx context.Context, state *tfsdk.State, data humanMembershipData) diag.Diagnostics {
	if r.team {
		return state.Set(ctx, &teamMemberModel{ID: data.ID, Organization: data.Organization, TeamID: data.TeamID, UserID: data.UserID, Role: data.Role})
	}
	return state.Set(ctx, &data.organizationMemberModel)
}
func (r *humanMembershipResource) identifier(data humanMembershipData) string {
	id := data.Organization.ValueString() + "/"
	if r.team {
		id += data.TeamID.ValueString() + "/"
	}
	return id + strconv.FormatInt(data.UserID.ValueInt64(), 10)
}
func (r *humanMembershipResource) refresh(ctx context.Context, data *humanMembershipData) error {
	var member upbound.HumanMember
	var err error
	if r.team {
		member, err = r.client.GetTeamMember(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.UserID.ValueInt64())
	} else {
		member, err = r.client.GetOrganizationMember(ctx, data.Organization.ValueString(), data.UserID.ValueInt64())
	}
	if err != nil {
		return err
	}
	data.ID = types.StringValue(r.identifier(*data))
	data.Role = types.StringValue(member.Role)
	return nil
}
func (r *humanMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.team {
		resp.Diagnostics.AddError("Import organization membership", "Establish membership through Upbound invitation acceptance, then import the existing organization/user_id relationship. Terraform does not send invitations.")
		return
	}
	data, diagnostics := r.model(ctx, req.Plan)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	_, err := r.client.GetTeamMember(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.UserID.ValueInt64())
	if err == nil {
		resp.Diagnostics.AddError("Team membership already exists", "Import the existing organization/team_id/user_id relationship before managing it with Terraform.")
		return
	}
	if !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to check team membership", err.Error())
		return
	}
	if err := r.client.PutTeamMember(upbound.WithCreateIntent(ctx), data.Organization.ValueString(), data.TeamID.ValueString(), data.UserID.ValueInt64(), data.Role.ValueString()); err != nil {
		if upbound.IsHumanMembershipMutationApplied(err) {
			data.ID = types.StringValue(r.identifier(data))
			resp.Diagnostics.Append(r.setState(ctx, &resp.State, data)...)
		}
		resp.Diagnostics.AddError("Unable to create team membership", err.Error())
		return
	}
	data.ID = types.StringValue(r.identifier(data))
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, data)...)
	if err := r.refresh(ctx, &data); err != nil {
		resp.Diagnostics.AddError("Unable to read created team membership", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, data)...)
}
func (r *humanMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	data, diagnostics := r.model(ctx, req.State)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	if err := r.refresh(ctx, &data); err != nil {
		if upbound.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read human membership", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, data)...)
}
func (r *humanMembershipResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	data, diagnostics := r.model(ctx, req.Plan)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	var err error
	if r.team {
		err = r.client.PutTeamMember(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.UserID.ValueInt64(), data.Role.ValueString())
	} else {
		err = r.client.PutOrganizationMember(ctx, data.Organization.ValueString(), data.UserID.ValueInt64(), data.Role.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to update human membership", err.Error())
		return
	}
	if err := r.refresh(ctx, &data); err != nil {
		resp.Diagnostics.AddError("Unable to read updated human membership", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, data)...)
}
func (r *humanMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	data, diagnostics := r.model(ctx, req.State)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() || !r.ready(&resp.Diagnostics) {
		return
	}
	var err error
	if r.team {
		err = r.client.DeleteTeamMember(ctx, data.Organization.ValueString(), data.TeamID.ValueString(), data.UserID.ValueInt64())
	} else {
		err = r.client.DeleteOrganizationMember(ctx, data.Organization.ValueString(), data.UserID.ValueInt64())
	}
	if err != nil && !upbound.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete human membership", err.Error())
	}
}
func (r *humanMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	expected := 2
	format := "organization/user_id"
	if r.team {
		expected = 3
		format = "organization/team_id/user_id"
	}
	if len(parts) != expected {
		resp.Diagnostics.AddError("Invalid import identifier", "Use "+format+".")
		return
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || part != strings.TrimSpace(part) || strings.ContainsAny(part, "\\?#%\x00\r\n\t") {
			resp.Diagnostics.AddError("Invalid import identifier", "Use "+format+" with nonempty identifiers.")
			return
		}
	}
	user, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil || user <= 0 || strconv.FormatInt(user, 10) != parts[len(parts)-1] {
		resp.Diagnostics.AddError("Invalid import identifier", "Use "+format+" with a positive canonical numeric user identifier.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), user)...)
	if r.team {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), parts[1])...)
	}
}
