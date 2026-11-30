package provider

import (
	"context"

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
