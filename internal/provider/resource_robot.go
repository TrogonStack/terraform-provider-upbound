package provider

import (
	"context"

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
