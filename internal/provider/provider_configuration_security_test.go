package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestProviderConfigureRejectsUnknownValues(t *testing.T) {
	for _, attribute := range []string{"token", "endpoint"} {
		t.Run(attribute, func(t *testing.T) {
			t.Setenv("UPBOUND_TOKEN", configurationToken())
			t.Setenv("UPBOUND_ENDPOINT", "http://127.0.0.1:1")
			response := configureProviderValues(t, map[string]tftypes.Value{
				attribute: tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			})
			if !response.Diagnostics.HasError() {
				t.Error("unresolved provider configuration must fail before publishing a client")
			}
			if response.ResourceData != nil || response.DataSourceData != nil {
				t.Error("unknown configuration must not publish a client")
			}
		})
	}
}

func TestProviderConfigureRejectsExplicitEmptyEndpoint(t *testing.T) {
	t.Setenv("UPBOUND_TOKEN", configurationToken())
	t.Setenv("UPBOUND_ENDPOINT", "http://127.0.0.1:1")
	response := configureProviderValues(t, map[string]tftypes.Value{
		"endpoint": tftypes.NewValue(tftypes.String, ""),
	})
	if !response.Diagnostics.HasError() || response.ResourceData != nil {
		t.Error("an explicitly empty endpoint must not silently select another endpoint")
	}
}
