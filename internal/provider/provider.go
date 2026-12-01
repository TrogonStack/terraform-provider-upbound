package provider

import (
	"context"
	"os"
	"strings"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.Provider = &upboundProvider{}

type upboundProvider struct {
	version string
}

type providerModel struct {
	Token    types.String `tfsdk:"token"`
	Endpoint types.String `tfsdk:"endpoint"`
}

func (p *upboundProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "upbound"
	resp.Version = p.version
}

func (p *upboundProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Upbound organizations, human memberships, repositories, teams, robots and repository access.",
		Attributes: map[string]schema.Attribute{
			"token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Upbound personal access token for management. Defaults to `UPBOUND_TOKEN` when omitted. Supply it through the environment rather than storing it in configuration.",
			},
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Upbound management API endpoint. Defaults to `UPBOUND_ENDPOINT`, then `https://api.upbound.io`. Requires HTTPS; loopback HTTP is allowed for local tests.",
			},
		},
	}
}

func (p *upboundProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Unknown Upbound management token", "The management token must be known before configuring the provider.")
	}
	if data.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Unknown Upbound endpoint", "The API endpoint must be known before configuring the provider.")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	token := os.Getenv("UPBOUND_TOKEN")
	if !data.Token.IsNull() {
		token = data.Token.ValueString()
	}
	if strings.TrimSpace(token) == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing Upbound management token", "Set token or the UPBOUND_TOKEN environment variable.")
		return
	}
	endpoint := os.Getenv("UPBOUND_ENDPOINT")
	if endpoint == "" {
		endpoint = upbound.DefaultEndpoint
	}
	if !data.Endpoint.IsNull() {
		endpoint = data.Endpoint.ValueString()
		if endpoint == "" {
			resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Empty Upbound endpoint", "An explicitly configured API endpoint must not be empty.")
			return
		}
	}
	client, err := upbound.NewClient(upbound.Config{Token: token, Endpoint: endpoint, HTTPClient: newRetryableClient(nil)})
	if err != nil {
		resp.Diagnostics.AddError("Invalid Upbound configuration", "The management token or API endpoint is invalid. Check the provider configuration without exposing credential values.")
		return
	}
	resp.DataSourceData = client
	resp.ResourceData = client
}

func (p *upboundProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newOrganizationResource,
		newOrganizationMemberResource,
		newTeamMemberResource,
		newRepositoryResource,
		newTeamResource,
		newRobotResource,
		newRobotTeamMembershipResource,
		newRepositoryPermissionResource,
	}
}

func (p *upboundProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &upboundProvider{version: version}
	}
}
