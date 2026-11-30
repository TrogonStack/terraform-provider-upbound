package provider

import (
	"os"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func liveProtocolDiagnostics(t *testing.T, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatal("live provider operation returned an error diagnostic")
		}
	}
}

func TestLive_RepositoryImportRead(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to opt into live read-only verification")
	}
	organization := os.Getenv("UPBOUND_LIVE_ORGANIZATION")
	repository := os.Getenv("UPBOUND_LIVE_REPOSITORY")
	if organization == "" || repository == "" || os.Getenv("UPBOUND_TOKEN") == "" {
		t.Fatal("TF_ACC=1 requires UPBOUND_TOKEN and explicit UPBOUND_LIVE_ORGANIZATION/UPBOUND_LIVE_REPOSITORY for live read-only verification")
	}
	if endpoint := os.Getenv("UPBOUND_ENDPOINT"); endpoint != "" && endpoint != upbound.DefaultEndpoint {
		t.Fatal("live verification requires the default Upbound management API endpoint")
	}
	server, err := providerserver.NewProtocol6WithError(New("live")())()
	if err != nil {
		t.Fatal("unable to initialize the live provider protocol")
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal("unable to read the live provider schema")
	}
	liveProtocolDiagnostics(t, schemas.Diagnostics)
	configurationType := schemas.Provider.ValueType().(tftypes.Object)
	attributes := make(map[string]tftypes.Value, len(configurationType.AttributeTypes))
	for name, attributeType := range configurationType.AttributeTypes {
		attributes[name] = tftypes.NewValue(attributeType, nil)
	}
	configuration, err := tfprotov6.NewDynamicValue(configurationType, tftypes.NewValue(configurationType, attributes))
	if err != nil {
		t.Fatal("unable to encode live provider configuration")
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &configuration})
	if err != nil {
		t.Fatal("unable to configure the live provider protocol")
	}
	liveProtocolDiagnostics(t, configured.Diagnostics)
	imported, err := server.ImportResourceState(t.Context(), &tfprotov6.ImportResourceStateRequest{TypeName: "upbound_repository", ID: organization + "/" + repository})
	if err != nil {
		t.Fatal("live repository import failed")
	}
	liveProtocolDiagnostics(t, imported.Diagnostics)
	if len(imported.ImportedResources) != 1 {
		t.Fatal("live import must identify one existing repository")
	}
	read, err := server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{TypeName: "upbound_repository", CurrentState: imported.ImportedResources[0].State})
	if err != nil {
		t.Fatal("live repository read failed")
	}
	liveProtocolDiagnostics(t, read.Diagnostics)
	if read.NewState == nil {
		t.Fatal("live repository read returned no state")
	}
	state, err := read.NewState.Unmarshal(schemas.ResourceSchemas["upbound_repository"].ValueType())
	if err != nil || state.IsNull() {
		t.Fatal("live repository read did not retain the existing object")
	}
	var values map[string]tftypes.Value
	if err := state.As(&values); err != nil {
		t.Fatal("live repository state could not be decoded")
	}
	for name, expected := range map[string]string{"id": organization + "/" + repository, "organization": organization, "name": repository} {
		var actual string
		if err := values[name].As(&actual); err != nil || actual != expected {
			t.Fatal("live repository identity does not match the explicit target")
		}
	}
	for _, name := range []string{"public", "publish"} {
		if values[name].IsKnown() && !values[name].IsNull() {
			continue
		}
		t.Fatal("live repository visibility and publishing status must be observed")
	}
}
