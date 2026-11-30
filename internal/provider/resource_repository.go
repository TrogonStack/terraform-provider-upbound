package provider

import (
	"context"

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
