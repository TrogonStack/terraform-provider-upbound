package provider

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func configurationToken() string {
	return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"configuration-fixture"}`)) + ".fixture"
}

func configureProvider(t *testing.T) *provider.ConfigureResponse {
	t.Helper()
	return configureProviderValues(t, nil)
}

func configureProviderValues(t *testing.T, configured map[string]tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	ctx := context.Background()
	p := New("test")()
	schemaResp := &provider.SchemaResponse{}
	p.Schema(ctx, provider.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatal("provider schema contains unexpected diagnostics")
	}
	object := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, attributeType := range object.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	for name, value := range configured {
		values[name] = value
	}
	raw := tftypes.NewValue(object, values)
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

func TestProviderMetadata(t *testing.T) {
	p := New("1.2.3")()
	resp := &provider.MetadataResponse{}
	p.Metadata(context.Background(), provider.MetadataRequest{}, resp)
	if resp.TypeName != "upbound" {
		t.Fatalf("expected type name upbound, got %s", resp.TypeName)
	}
	if resp.Version != "1.2.3" {
		t.Fatalf("expected version 1.2.3, got %s", resp.Version)
	}
}

func TestProviderConfigurationSchema(t *testing.T) {
	response := &provider.SchemaResponse{}
	New("test")().Schema(t.Context(), provider.SchemaRequest{}, response)
	token, ok := response.Schema.Attributes["token"].(schema.StringAttribute)
	if !ok || !token.Optional || !token.Sensitive {
		t.Error("token must be an optional sensitive string with environment fallback")
	}
	endpoint, ok := response.Schema.Attributes["endpoint"].(schema.StringAttribute)
	if !ok || !endpoint.Optional {
		t.Error("endpoint must be an optional string")
	}
	if _, exists := response.Schema.Attributes["organization"]; exists {
		t.Error("organization belongs to each resource rather than provider configuration")
	}
}

func TestProviderConfigureRequiresToken(t *testing.T) {
	t.Setenv("UPBOUND_TOKEN", "")
	t.Setenv("UPBOUND_ENDPOINT", "")
	response := configureProvider(t)
	if !response.Diagnostics.HasError() {
		t.Error("missing management token must produce a configuration error")
	}
	if response.ResourceData != nil || response.DataSourceData != nil {
		t.Error("invalid configuration must not publish a client")
	}
}

func TestProviderConfigureSharesUpboundClient(t *testing.T) {
	t.Setenv("UPBOUND_TOKEN", configurationToken())
	t.Setenv("UPBOUND_ENDPOINT", "http://127.0.0.1:1")
	response := configureProvider(t)
	if response.Diagnostics.HasError() {
		t.Fatal("valid environment configuration must succeed without authenticating")
	}
	client, ok := response.ResourceData.(*upbound.Client)
	if !ok || client == nil {
		t.Fatal("resources must receive a typed Upbound client")
	}
	if response.DataSourceData != response.ResourceData {
		t.Error("resources and data sources must share the same client")
	}
}

func TestProviderDataSources(t *testing.T) {
	if got := New("test")().DataSources(t.Context()); len(got) != 0 {
		t.Fatalf("expected no data sources, got %d", len(got))
	}
}
