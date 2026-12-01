package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func TestManagementResourceProtocolSchemas(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("provider schema failed: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}
	resources := []string{
		"upbound_organization",
		"upbound_organization_member",
		"upbound_team_member",
		"upbound_repository",
		"upbound_team",
		"upbound_robot",
		"upbound_robot_team_membership",
		"upbound_repository_permission",
	}
	for _, name := range resources {
		t.Run(name, func(t *testing.T) {
			resourceSchema := response.ResourceSchemas[name]
			if resourceSchema == nil {
				t.Fatalf("Terraform protocol did not expose %s", name)
			}
			for _, attribute := range resourceSchema.Block.Attributes {
				if attribute.Name == "id" && attribute.Computed {
					return
				}
			}
			t.Fatal("resource has no computed identifier for imports and references")
		})
	}
}
