package provider

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

func TestProviderConfigurationErrorsRedactInputs(t *testing.T) {
	const privateValue = "configuration-private-sentinel"
	for _, configured := range []map[string]tftypes.Value{
		{"token": tftypes.NewValue(tftypes.String, privateValue)},
		{"endpoint": tftypes.NewValue(tftypes.String, "https://"+privateValue+"@api.example")},
	} {
		t.Setenv("UPBOUND_TOKEN", configurationToken())
		t.Setenv("UPBOUND_ENDPOINT", "http://127.0.0.1:1")
		response := configureProviderValues(t, configured)
		if !response.Diagnostics.HasError() || response.ResourceData != nil {
			t.Fatal("invalid credentials or endpoints must not configure a client")
		}
		for _, diagnostic := range response.Diagnostics {
			if strings.Contains(diagnostic.Summary()+diagnostic.Detail(), privateValue) {
				t.Fatal("configuration diagnostics exposed supplied credential material")
			}
		}
	}
}

func TestProviderConfigurationDoesNotAuthenticate(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		response.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	t.Setenv("UPBOUND_TOKEN", configurationToken())
	t.Setenv("UPBOUND_ENDPOINT", server.URL)
	response := configureProvider(t)
	if response.Diagnostics.HasError() || response.ResourceData == nil {
		t.Fatal("valid provider configuration must succeed without an API request")
	}
	if requests.Load() != 0 {
		t.Fatal("provider configuration unexpectedly contacted the API")
	}
}
