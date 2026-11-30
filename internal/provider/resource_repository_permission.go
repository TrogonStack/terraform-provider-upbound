package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
			},
		},
	}
}
