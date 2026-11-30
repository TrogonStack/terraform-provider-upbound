package provider

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func TestProviderClientRejectsCredentialRedirects(t *testing.T) {
	var redirectedRequests atomic.Int64
	destination := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		redirectedRequests.Add(1)
		response.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		http.Redirect(response, request, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	t.Setenv("UPBOUND_TOKEN", configurationToken())
	t.Setenv("UPBOUND_ENDPOINT", source.URL)
	response := configureProvider(t)
	if response.Diagnostics.HasError() {
		t.Fatal("fixture provider configuration failed")
	}
	client, ok := response.ResourceData.(*upbound.Client)
	if !ok {
		t.Fatal("expected the configured Upbound client")
	}
	_, _ = client.GetRepository(t.Context(), "test-org", "widgets")
	if redirectedRequests.Load() != 0 {
		t.Fatal("the retry transport forwarded a management credential request through a redirect")
	}
}
